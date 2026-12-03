package telegram

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPollReceiptsAcrossOutage(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		if n == 3 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintf(w, `{"ok":true,"result":[{"update_id":%d,"poll_answer":{}}]}`, n)
	}))
	defer srv.Close()
	now := time.Unix(100, 0)
	c := NewPollReceiptClient(srv.Client(), func() time.Time { return now })
	fetch := func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/getUpdates", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	fetch()
	now = now.Add(time.Second)
	fetch()
	now = now.Add(25 * time.Second)
	if got := c.take(2); got.Received != 101 || got.ContinuousSince != 100 {
		t.Fatal(got)
	}
	fetch()
	now = now.Add(time.Second)
	fetch()
	if got := c.take(4); got.FirstDelay(102, 200) != nil {
		t.Fatalf("backlog timed: %v", got)
	}
}
