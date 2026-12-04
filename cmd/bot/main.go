package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/vaporon4a/movie-helper/internal/agenda"
	"github.com/vaporon4a/movie-helper/internal/ai"
	"github.com/vaporon4a/movie-helper/internal/aiwork"
	"github.com/vaporon4a/movie-helper/internal/clubprofile"
	"github.com/vaporon4a/movie-helper/internal/clubreminder"
	"github.com/vaporon4a/movie-helper/internal/config"
	"github.com/vaporon4a/movie-helper/internal/content"
	"github.com/vaporon4a/movie-helper/internal/daily"
	"github.com/vaporon4a/movie-helper/internal/facts"
	"github.com/vaporon4a/movie-helper/internal/factsource"
	"github.com/vaporon4a/movie-helper/internal/featurevote"
	"github.com/vaporon4a/movie-helper/internal/filmresearch"
	"github.com/vaporon4a/movie-helper/internal/gemini"
	"github.com/vaporon4a/movie-helper/internal/groq"
	"github.com/vaporon4a/movie-helper/internal/interaction"
	"github.com/vaporon4a/movie-helper/internal/meme"
	"github.com/vaporon4a/movie-helper/internal/recovery"
	"github.com/vaporon4a/movie-helper/internal/scheduler"
	"github.com/vaporon4a/movie-helper/internal/scheduleui"
	"github.com/vaporon4a/movie-helper/internal/storage"
	"github.com/vaporon4a/movie-helper/internal/telegram"
	"github.com/vaporon4a/movie-helper/internal/tmdb"
)

func main() {
	if err := run(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.Level}))
	slog.SetDefault(log)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	lock, err := lockDB(cfg.DBPath)
	if err != nil {
		return err
	}
	defer lock.Close()
	store, err := storage.Open(ctx, cfg.DBPath)
	if err != nil {
		return errors.New("cannot open or migrate database")
	}
	defer closeStore(store, log)
	if err = recoverBotState(ctx, store); err != nil {
		return err
	}
	pollReceipts := telegram.NewPollReceiptClient(&http.Client{Timeout: 35 * time.Second}, time.Now)
	var handler *telegram.Handler
	b, err := bot.New(cfg.Token, bot.WithDefaultHandler(func(handlerCtx context.Context, telegramBot *bot.Bot, update *models.Update) {
		if handler != nil {
			handler.Handle(handlerCtx, telegramBot, update)
		}
	}), bot.WithWorkers(1), bot.WithNotAsyncHandlers(),
		bot.WithHTTPClient(25*time.Second, pollReceipts),
		bot.WithAllowedUpdates(bot.AllowedUpdates{"message", "callback_query", "my_chat_member", "poll", "poll_answer", "message_reaction", "message_reaction_count"}),
		bot.WithErrorsHandler(func(err error) { log.Warn("telegram polling error") }))
	if err != nil {
		return errors.New("telegram initialization failed; check token and connection")
	}
	username, err := telegramIdentity(ctx, b)
	if err != nil {
		return err
	}
	configureTelegramMenu(ctx, b, log)
	redirect := func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	provider, primaryAI, secondaryAI := buildContentProvider(cfg, store, log, redirect)
	titles := ai.FeatureTitleGenerator{Primary: primaryAI, Secondary: secondaryAI, PrimaryTimeout: 30 * time.Second, SecondaryTimeout: 20 * time.Second, Log: log}

	dailyService, err := daily.NewService(store, provider, log, cfg.AIResultMode == "background")
	if err != nil {
		return err
	}
	handler, err = telegram.NewHandler(b, dailyService, cfg.Chats, username, log, time.Now)
	if err != nil {
		return err
	}
	handler.FilmBallots = store
	handler.PollReceipts = pollReceipts
	handler.Feedback = store
	handler.ProfilePanels = store
	handler.DailyMenu = daily.NewMenuService(store, store, log)
	handler.Interactions = interaction.New(store)
	handler.Panels = store
	handler.Agenda = agenda.New(store)
	handler.Recovery = recovery.New(store)
	handler.ScheduleUI = scheduleui.New(store, store)
	s, err := scheduler.New(store, telegram.Sender{API: b, Feedback: store, Log: log, Now: time.Now}, provider, cfg.Chats, log, time.Now)
	if err != nil {
		return err
	}
	s.BackgroundOnly = cfg.AIResultMode == "background"
	handler.Roasts = store
	handler.Club = clubreminder.NewService(store, time.Now, log)
	var workers sync.WaitGroup
	uiMaintenance := interaction.Maintenance{Store: store, Remover: handler, Log: log}
	workers.Go(func() { uiMaintenance.Run(ctx) })
	reminders := &clubreminder.Coordinator{Store: store, Sender: telegram.ClubSender{API: b}, Allowed: cfg.Chats, Log: log, Now: time.Now}
	workers.Go(func() { reminders.Run(ctx) })
	roasts := clubreminder.RoastPublisher{Store: store, Sender: reminders.Sender, Allowed: cfg.Chats, Log: log}
	workers.Go(func() { roasts.Run(ctx) })
	workers.Go(func() { s.Run(ctx) })
	if err = startAIWork(ctx, cfg, store, provider, titles, primaryAI, secondaryAI, log, &workers); err != nil {
		return err
	}
	if err = startFeatureVoting(ctx, store, b, handler, cfg.Chats, log, &workers); err != nil {
		return err
	}
	if err = startClubProfile(ctx, cfg, store, b, handler, log, &workers); err != nil {
		return err
	}
	log.Info("bot started", "allowed_chats", len(cfg.Chats), "ai_result_mode", cfg.AIResultMode, "gemini_model", cfg.GeminiModel, "gemini_meme_model", cfg.GeminiMemeModel, "gemini_enabled", cfg.GeminiKey != "", "groq_model", cfg.GroqModel, "groq_enabled", cfg.GroqKey != "", "tmdb_enabled", cfg.TMDBToken != "")
	b.Start(ctx)
	cancel()
	workers.Wait()
	log.Info("bot stopped")
	return nil
}

func buildContentProvider(cfg config.Config, store *storage.Store, log *slog.Logger, redirect func(*http.Request, []*http.Request) error) (*content.Provider, ai.Generator, ai.Generator) {
	sourceHTTP := &http.Client{Timeout: 12 * time.Second, CheckRedirect: redirect}
	memes := &meme.Client{HTTP: sourceHTTP, BaseURL: "https://meme-api.com", Subreddits: cfg.Subreddits}
	provider := &content.Provider{
		Memes: memes, History: store,
	}
	fallback := &content.Fallback{Log: log, PrimaryTimeout: content.GeminiSelectionTimeout, SecondaryTimeout: content.GroqSelectionTimeout}
	var primary, secondary ai.Generator
	if cfg.GeminiKey != "" {
		client := &gemini.Client{HTTP: &http.Client{Timeout: content.GeminiRequestTimeout, CheckRedirect: redirect}, BaseURL: "https://generativelanguage.googleapis.com/v1beta", Key: cfg.GeminiKey, Reviews: store, Model: cfg.GeminiModel, Budget: store, DailyLimit: cfg.GeminiDailyLimit, Now: time.Now, Log: log}
		memeClient := *client
		memeClient.Model = cfg.GeminiMemeModel
		fallback.Primary, primary = &memeClient, client
	}
	if cfg.GroqKey != "" {
		client := &groq.Client{HTTP: &http.Client{Timeout: content.GroqRequestTimeout, CheckRedirect: redirect}, BaseURL: "https://api.groq.com/openai/v1", Key: cfg.GroqKey, Reviews: store, Model: cfg.GroqModel, Budget: storage.ProviderBudget{Store: store, Provider: "groq"}, DailyLimit: cfg.GroqDailyLimit, Now: time.Now, Log: log}
		fallback.Secondary, secondary = client, client
	}
	if fallback.Primary != nil || fallback.Secondary != nil {
		provider.Editor = fallback
	} else {
		log.Warn("AI disabled: automatic publishing unavailable")
	}
	catalog := &tmdb.Client{HTTP: sourceHTTP, BaseURL: "https://api.themoviedb.org/3", Token: cfg.TMDBToken, Log: log}
	if cfg.TMDBToken != "" && (primary != nil || secondary != nil) {
		provider.FactPipeline = &facts.Pipeline{Catalog: catalog, Source: &factsource.Source{HTTP: sourceHTTP, IDs: catalog, WikidataURL: "https://www.wikidata.org", WikipediaURL: "https://ru.wikipedia.org", Log: log}, Cache: store, History: store, Selector: &content.FactSelector{Primary: primary, Secondary: secondary, Fallback: fallback}, Now: time.Now, Log: log}
	}
	return provider, primary, secondary
}

func startAIWork(ctx context.Context, cfg config.Config, store *storage.Store, provider *content.Provider, titles ai.FeatureTitleGenerator, primary, secondary ai.Generator, log *slog.Logger, workers *sync.WaitGroup) error {
	if err := store.ConfigureFilmResearch(ctx, cfg.FilmResearchMode, cfg.FilmResearchChats); err != nil {
		return err
	}
	sourceHTTP := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	catalog := &tmdb.Client{HTTP: sourceHTTP, BaseURL: "https://api.themoviedb.org/3", Token: cfg.TMDBToken, Log: log}
	researchPrimary := primary
	if client, ok := primary.(*gemini.Client); ok {
		copyClient := *client
		copyClient.Temperature = new(0.3)
		copyClient.Model = cfg.ResearchGeminiModel
		researchPrimary = &copyClient
	}
	researchSecondary := secondary
	if client, ok := secondary.(*groq.Client); ok {
		copyClient := *client
		copyClient.MaxCompletionTokens = 4096
		copyClient.Temperature = new(0.3)
		copyClient.Model = cfg.ResearchGroqModel
		if strings.HasPrefix(copyClient.Model, "openai/gpt-oss-") {
			copyClient.ReasoningEffort = "low"
		}
		researchSecondary = &copyClient
	}
	researcher := content.ResearchPreparer{Store: store, Primary: researchPrimary, Secondary: researchSecondary, Log: log, Sources: []filmresearch.Source{catalog, &factsource.Source{HTTP: sourceHTTP, IDs: catalog, WikidataURL: "https://www.wikidata.org", WikipediaURL: "https://ru.wikipedia.org", Log: log}}}
	if client, ok := secondary.(*groq.Client); ok {
		copyClient := *client
		copyClient.MaxCompletionTokens = 1800
		secondary = &copyClient
	}
	clubRefiller := content.ClubRefiller{Store: store, Primary: primary, Secondary: secondary}
	contentRefiller := &content.Refiller{Store: store, Provider: provider, Log: log}
	titleRefiller := featurevote.TitleRefiller{Store: store, Generator: titles}
	coordinator, err := aiwork.NewCoordinator(store, map[string]aiwork.Executor{
		aiwork.RoastRefill: lowPriorityRoasts(store, primary, secondary), aiwork.FilmResearch: researcher, aiwork.FactRefill: contentRefiller, aiwork.MemeRefill: contentRefiller, aiwork.FeatureTitle: titleRefiller, aiwork.ClubReminderRefill: clubRefiller,
	}, log, time.Now)
	if err != nil {
		return err
	}
	workers.Go(func() { coordinator.Run(ctx) })
	return nil
}

func startFeatureVoting(ctx context.Context, store *storage.Store, api telegram.API, handler *telegram.Handler, allowed map[int64]bool, log *slog.Logger, workers *sync.WaitGroup) error {
	service, err := featurevote.NewService(store, log, time.Now, featurevote.RandomToken)
	if err != nil {
		return err
	}
	handler.Features = service
	sender := telegram.FeatureSender{API: api, Username: handler.Username}
	coordinator, err := featurevote.NewCoordinator(store, sender, allowed, log, time.Now, featurevote.RandomToken)
	if err != nil {
		return err
	}
	workers.Go(func() { coordinator.Run(ctx) })
	return nil
}

func startClubProfile(ctx context.Context, cfg config.Config, store *storage.Store, api *bot.Bot, handler *telegram.Handler, log *slog.Logger, workers *sync.WaitGroup) error {
	sender, err := telegram.NewProfileSender(api, log, time.Now)
	if err != nil {
		return err
	}
	service, err := clubprofile.NewService(store, clubprofile.ProfileQuestions{History: store}, cfg.Chats, log, time.Now)
	if err != nil {
		return err
	}
	handler.Profile = service
	handler.Statistics = &clubprofile.StatisticsService{Reports: store, Reader: store, Settings: store, Allowed: cfg.Chats, Now: time.Now, Log: log}
	statistics := &clubprofile.StatisticsCoordinator{Store: store, Reader: store, Sender: telegram.ClubSender{API: api}, Allowed: cfg.Chats, Now: time.Now, Log: log}
	workers.Go(func() { statistics.Run(ctx) })
	coordinator, err := clubprofile.NewCoordinator(service, sender)
	if err != nil {
		return err
	}
	workers.Go(func() { coordinator.Run(ctx) })
	catalog := &tmdb.Client{HTTP: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, BaseURL: "https://api.themoviedb.org/3", Token: cfg.TMDBToken, Log: log}
	watches, err := clubprofile.NewWatchService(store, catalog, cfg.Chats, log, time.Now)
	if err != nil {
		return err
	}
	handler.Watches = watches
	handler.WatchDialog = watches
	workers.Go(func() { watches.Run(ctx, handler) })
	cleanup := clubprofile.CleanupWorker{Store: store, Transport: telegram.ProfileCleaner{API: api}, Allowed: cfg.Chats, Log: log, Now: time.Now}
	workers.Go(func() { cleanup.Run(ctx) })
	return nil
}

// The deployment target is Linux. flock prevents two processes from recovering
// each other's in-flight deliveries when they accidentally share a volume.
func lockDB(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, errors.New("cannot create data directory")
	}
	// #nosec G304 -- DB_PATH is administrator-configured and the parent is created mode 0700.
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, errors.New("cannot open database lock")
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if closeErr := f.Close(); closeErr != nil {
			return nil, errors.New("cannot close database lock")
		}
		return nil, errors.New("database is already in use")
	}
	return f, nil
}

func recoverBotState(ctx context.Context, store *storage.Store) error {
	var err error
	if err = store.Recover(ctx); err != nil {
		return errors.New("cannot recover delivery state")
	}
	if err = store.RecoverStatistics(ctx); err != nil {
		return errors.New("cannot recover club statistics")
	}
	if err = store.RecoverClub(ctx); err != nil {
		return errors.New("cannot recover club reminders")
	}
	if err = store.MigrateClubProfile(ctx, time.Now()); err != nil {
		return errors.New("cannot migrate movie poll evidence")
	}
	if err = store.RecoverProfilePolls(ctx, time.Now()); err != nil {
		return errors.New("cannot recover movie poll state")
	}
	if err = store.RecoverFeatureRounds(ctx); err != nil {
		return errors.New("cannot recover feature vote state")
	}
	return nil
}

func telegramIdentity(ctx context.Context, b *bot.Bot) (string, error) {
	me, err := b.GetMe(ctx)
	if err != nil {
		return "", errors.New("cannot identify Telegram bot")
	}
	// Do not silently delete a webhook belonging to an existing deployment.
	wh, err := b.GetWebhookInfo(ctx)
	if err != nil {
		return "", errors.New("cannot check webhook state")
	}
	if wh.URL != "" {
		return "", errors.New("webhook is active; remove it before running polling")
	}
	return me.Username, nil
}

func closeStore(store *storage.Store, log *slog.Logger) {
	if err := store.Close(); err != nil {
		log.Warn("database close failed")
	}
}

// Reserve at least a quarter of each provider's shared daily budget for other jobs.
func lowPriorityRoasts(store *storage.Store, primary, secondary ai.Generator) content.RoastRefiller {
	r := content.RoastRefiller{Store: store}
	if c, ok := primary.(*gemini.Client); ok && c.DailyLimit > 1 {
		v := *c
		v.DailyLimit = c.DailyLimit * 3 / 4
		r.Primary = &v
	}
	if c, ok := secondary.(*groq.Client); ok && c.DailyLimit > 1 {
		v := *c
		v.DailyLimit = c.DailyLimit * 3 / 4
		r.Secondary = &v
	}
	return r
}
