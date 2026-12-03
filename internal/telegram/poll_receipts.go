package telegram

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"sync"
	"time"

	"github.com/vaporon4a/movie-helper/internal/clubprofile"
)

// PollReceiptClient timestamps answer batches before the SDK's serial command handler.
// Unavailable or evicted receipts affect speed only. Voting continues as usual.
type PollReceiptClient struct {
	client *http.Client
	now    func() time.Time
	// Only the SDK's single getUpdates loop accesses these fields.
	last, since time.Time
	mu          sync.Mutex
	receipts    [2048]struct {
		id     int64
		timing clubprofile.BallotTiming
	}
}

func NewPollReceiptClient(client *http.Client, now func() time.Time) *PollReceiptClient {
	return &PollReceiptClient{client: client, now: now}
}
func (c *PollReceiptClient) Do(req *http.Request) (*http.Response, error) {
	if path.Base(req.URL.Path) != "getUpdates" {
		return c.client.Do(req)
	}
	start := c.now()
	resp, err := c.client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		c.last = time.Time{}
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		c.last = time.Time{}
		return nil, err
	}
	arrived := c.now()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	c.record(body, start, arrived)
	return resp, nil
}
func (c *PollReceiptClient) record(body []byte, start, arrived time.Time) {
	var batch struct {
		OK     bool
		Result []struct {
			ID     int64     `json:"update_id"`
			Answer *struct{} `json:"poll_answer"`
		}
	}
	if json.Unmarshal(body, &batch) != nil || !batch.OK {
		c.last = time.Time{}
		return
	}
	// A pause between requests or a full Telegram batch may have queued votes.
	// Normal idle long polls spend their time inside the HTTP request.
	if c.last.IsZero() || start.Sub(c.last) > 5*time.Second || len(batch.Result) >= 100 {
		c.since = arrived
	}
	c.last = arrived
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, u := range batch.Result {
		if u.Answer == nil || u.ID <= 0 {
			continue
		}
		entry := &c.receipts[u.ID%int64(len(c.receipts))]
		entry.id = u.ID
		entry.timing = clubprofile.BallotTiming{Received: arrived.Unix(), ContinuousSince: c.since.Unix()}
	}
}
func (c *PollReceiptClient) take(id int64) clubprofile.BallotTiming {
	if c == nil || id <= 0 {
		return clubprofile.BallotTiming{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := &c.receipts[id%int64(len(c.receipts))]
	if entry.id != id {
		return clubprofile.BallotTiming{}
	}
	entry.id = 0
	return entry.timing
}
