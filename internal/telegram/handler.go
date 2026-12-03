package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/vaporon4a/movie-helper/internal/clubprofile"
	"github.com/vaporon4a/movie-helper/internal/daily"
	"github.com/vaporon4a/movie-helper/internal/featurevote"
)

var errMissingDependency = errors.New("telegram handler dependencies are required")
var errResponseSent = errors.New("telegram response already sent")

func Command(text, username string) (string, string) {
	parts := strings.SplitN(strings.TrimSpace(text), " ", 2)
	if len(parts) == 0 || !strings.HasPrefix(parts[0], "/") {
		return "", ""
	}
	command, target, qualified := strings.Cut(parts[0], "@")
	if qualified && !strings.EqualFold(target, username) {
		return "", ""
	}
	args := ""
	if len(parts) == 2 {
		args = strings.TrimSpace(parts[1])
	}
	return strings.ToLower(command), args
}

func (h *Handler) Handle(ctx context.Context, _ *bot.Bot, update *models.Update) {
	timeout := 25 * time.Second
	if update.Message != nil {
		if command, _ := Command(update.Message.Text, h.Username); command == "/preview" {
			timeout = daily.PreviewTimeout
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch {
	case update.MessageReaction != nil || update.MessageReactionCount != nil:
		h.handleReactions(ctx, update)
	case update.MyChatMember != nil:
		h.handleMembership(ctx, update.MyChatMember)
	case update.PollAnswer != nil:
		a := update.PollAnswer
		if h.FilmBallots != nil && a.User != nil && a.VoterChat == nil {
			if err := h.FilmBallots.SaveFilmBallot(ctx, a.PollID, update.ID, a.User.ID, a.User.FirstName, a.OptionIDs, h.Allowed, h.PollReceipts.take(update.ID)); err != nil {
				h.Log.WarnContext(ctx, "film ballot not saved", "reason", "invalid_or_storage")
			}
		}
	case update.Poll != nil:
		h.handleProfilePoll(ctx, update)
	case update.CallbackQuery != nil:
		h.callback(ctx, update)
	case update.Message != nil:
		h.handleMessage(ctx, update)
	}
}

func (h *Handler) handleMembership(ctx context.Context, member *models.ChatMemberUpdated) {
	left := member.NewChatMember.Type == models.ChatMemberTypeLeft || member.NewChatMember.Type == models.ChatMemberTypeBanned
	if h.Allowed[member.Chat.ID] && left {
		if err := h.Daily.Suspend(ctx, member.Chat.ID); err != nil {
			h.Log.Error("could not suspend chat", "chat_id", member.Chat.ID)
		}
	}
}

func (h *Handler) handleMessage(ctx context.Context, update *models.Update) {
	message := update.Message
	if message.From != nil {
		ctx = context.WithValue(ctx, requesterKey{}, message.From.ID)
	}
	command, args := Command(message.Text, h.Username)
	if h.handleBasicMessage(ctx, message, command, args) {
		return
	}
	if command == "" && (message.From == nil || message.From.IsBot || message.SenderChat != nil) {
		return
	}
	if message.From == nil || message.From.IsBot || message.SenderChat != nil {
		h.reply(ctx, message.Chat.ID, "Отправьте команду от своего имени.")
		return
	}
	if command == "" {
		h.routeInputReply(ctx, update)
		return
	}

	handled, err := h.handleClubCommand(ctx, update, command, args)
	if !handled {
		handled, err = h.handleProfileCommand(ctx, update, command, args)
	}
	if !handled {
		handled, err = h.handleFeatureCommand(ctx, update, command, args)
	}
	if !handled {
		handled, err = h.handleDailyCommand(ctx, update, command, args)
	}
	if !handled {
		h.reply(ctx, message.Chat.ID, "Команды: /help")
		return
	}
	h.finishCommand(ctx, message.Chat.ID, command, err)
}

func (h *Handler) handleBasicMessage(ctx context.Context, message *models.Message, command, args string) bool {
	if command == "/id" {
		h.reply(ctx, message.Chat.ID, fmt.Sprintf("ID чата: %d", message.Chat.ID))
		return true
	}
	if message.Chat.Type == models.ChatTypePrivate {
		h.handlePrivate(ctx, message, command, args)
		return true
	}
	if !h.Allowed[message.Chat.ID] || (message.Chat.Type != models.ChatTypeGroup && message.Chat.Type != models.ChatTypeSupergroup) {
		return true
	}
	if message.MigrateToChatID != 0 || message.MigrateFromChatID != 0 {
		h.handleMigration(ctx, message)
		return true
	}
	if command == "" && !isIdeaReply(message) && (h.DailyMenu == nil || message.ReplyToMessage == nil) {
		return true
	}
	if err := h.Daily.EnsureChat(ctx, message.Chat.ID); err != nil {
		h.problem(ctx, message.Chat.ID)
		return true
	}
	if h.handleReference(ctx, message.Chat.ID, command) {
		return true
	}
	return false
}

func (h *Handler) handlePrivate(ctx context.Context, message *models.Message, command, args string) {
	chatID := message.Chat.ID
	if command == "/start" && strings.HasPrefix(args, "ideas_") && h.Features != nil && message.From != nil {
		h.sendFeatureList(ctx, chatID, message.From.ID, strings.TrimPrefix(args, "ideas_"), 0, 0)
		return
	}
	switch command {
	case "/start", "/help":
		h.finishCommand(ctx, chatID, command, h.showMenu(ctx, chatID, 0, "help", true))
	case "/about":
		h.finishCommand(ctx, chatID, command, h.showMenu(ctx, chatID, 0, "about", true))
	case "/settings", "/help_manage", "/help_admin":
		h.finishCommand(ctx, chatID, command, h.showMenu(ctx, chatID, 0, "home", true))
	}
}

func (h *Handler) handleMigration(ctx context.Context, message *models.Message) {
	oldChatID := message.Chat.ID
	if message.MigrateFromChatID != 0 {
		oldChatID = message.MigrateFromChatID
	}
	if err := h.Daily.Suspend(ctx, oldChatID); err != nil {
		h.Log.Error("could not suspend migrated chat", "chat_id", oldChatID)
	}
	h.reply(ctx, message.Chat.ID, "Чат преобразован: рассылка приостановлена. Обновите ALLOWED_CHAT_IDS на сервере и настройте расписание в новом чате. Старая история остаётся в базе.")
}

func (h *Handler) handleReference(ctx context.Context, chatID int64, command string) bool {
	var page string
	switch command {
	case "/start", "/help":
		page = "help"
	case "/help_manage", "/help_admin":
		page = "advanced"
	case "/recovery":
		page = recoveryPage
	case "/about":
		page = "about"
	default:
		return false
	}
	h.finishCommand(ctx, chatID, command, h.showMenu(ctx, chatID, 0, page, false))
	return true
}

func (h *Handler) finishCommand(ctx context.Context, chatID int64, command string, err error) {
	if errors.Is(err, errResponseSent) {
		return
	}
	if err == nil {
		h.reply(ctx, chatID, "Готово. Изменения расписания действуют со следующего будущего времени публикации.")
		return
	}
	if errors.Is(err, daily.ErrDuplicate) || errors.Is(err, clubprofile.ErrDuplicate) {
		h.reply(ctx, chatID, "Уже обработано или такой материал уже есть.")
		return
	}
	if errors.Is(err, featurevote.ErrDuplicate) {
		h.reply(ctx, chatID, "Такая идея уже есть в этом чате.")
		return
	}
	if errors.Is(err, featurevote.ErrRateLimit) {
		h.reply(ctx, chatID, fmt.Sprintf("Можно предложить не более %d новых идей за 7 дней.", featurevote.MaxIdeasPerWeek))
		return
	}
	if errors.Is(err, featurevote.ErrActiveRound) {
		h.reply(ctx, chatID, "В этом чате уже идёт голосование за функции.")
		return
	}
	if errors.Is(err, featurevote.ErrNotFound) {
		h.reply(ctx, chatID, "Активные идеи или указанный объект не найдены.")
		return
	}
	if errors.Is(err, featurevote.ErrConflict) {
		h.reply(ctx, chatID, "Действие недоступно в текущем состоянии. Возможно, идея уже участвует в открытом голосовании.")
		return
	}
	h.Log.Warn("command not applied", "command", command, "chat_id", chatID)
	h.reply(ctx, chatID, "Не удалось применить команду. Проверьте формат, часовой пояс, ID и состояние материала. /help")
}

func (h *Handler) routeInputReply(ctx context.Context, u *models.Update) {
	if h.handleWatchDialogReply(ctx, u) || h.handleScheduleReply(ctx, u.Message) || h.handleDailyTimeReply(ctx, u.Message) {
		return
	}
	h.handleIdeaReply(ctx, u)
}
