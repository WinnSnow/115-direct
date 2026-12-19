package rsssub

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/local/115-direct/internal/store"
)

func TestSourceEditDuringSubscriptionCheck(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	sub := &store.RSSSubscription{
		ID: "sub", Query: "Series", Sources: []string{"rss:old"}, Enabled: true, MinResolution: 2160,
	}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	// A user saves another source while the original search is still fetching its feed.
	want := []string{"rss:old", "rss:jackett"}
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edit := *sub
		edit.Sources = want
		if err := st.PutRSSSubscription(ctx, &edit); err != nil {
			t.Error(err)
		}
		io.WriteString(w, "<rss><channel><title>Series</title></channel></rss>")
	}))
	defer feed.Close()
	svc := NewService(st, nil, nil, feed.Client())
	if err := st.PutSetting(ctx, "rss_external_sources", ExternalSourcesConfig{
		CustomFeeds: []CustomRSSFeed{{ID: "old", URL: feed.URL, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CheckSubscription(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetRSSSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Sources, want) || got.LastCheckedAt == nil || got.LastStatus != "up_to_date" {
		t.Fatalf("after check: sources=%v status=%s checked=%v", got.Sources, got.LastStatus, got.LastCheckedAt)
	}
}

type emptyFeedTransport struct{}

func (emptyFeedTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("<rss><channel><title>Test</title></channel></rss>")),
	}, nil
}

func TestExistingSubscriptionFollowsCurrentDefaults(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	svc := NewService(st, nil, nil, &http.Client{Transport: emptyFeedTransport{}})
	sub := &store.RSSSubscription{ID: "sub", Query: "Series", Sources: []string{}, Enabled: true}
	if err := st.PutRSSSubscription(ctx, sub); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true, false} {
		if err := st.PutSetting(ctx, "rss_external_sources", ExternalSourcesConfig{
			CustomFeeds: []CustomRSSFeed{{
				ID: "jackett", URL: "https://example.invalid/rss?q={query}", Enabled: true, DefaultEnabled: enabled,
			}},
		}); err != nil {
			t.Fatal(err)
		}
		saved, err := st.GetRSSSubscription(ctx, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		res, err := svc.Search(ctx, searchReqFromSub(saved))
		if err != nil {
			t.Fatal(err)
		}
		got := slices.ContainsFunc(res.SourceResults, func(s SourceStatus) bool { return s.ID == "rss:jackett" })
		if got != enabled {
			t.Fatalf("Jackett selected=%t, want default_enabled=%t", got, enabled)
		}
	}
}
