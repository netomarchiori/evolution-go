package poll_service

import (
	"context"
	"testing"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/config"
	"github.com/evolution-foundation/evolution-go/pkg/internal/testdb"
	logger_wrapper "github.com/evolution-foundation/evolution-go/pkg/logger"
	"github.com/evolution-foundation/evolution-go/pkg/poll/model"
	"gorm.io/gorm"
)

func newService(t *testing.T) (PollService, *gorm.DB) {
	t.Helper()

	db := testdb.New(t)
	logs := logger_wrapper.NewLoggerManager(&config.Config{LogDirectory: t.TempDir()})

	return NewPollService(db, logs), db
}

func vote(pollID, voterJid string, options []string, votedAt time.Time) *model.PollVote {
	return &model.PollVote{
		CompanyID:       "company-1",
		InstanceID:      "instance-1",
		PollMessageID:   pollID,
		PollChatJid:     "5511@g.us",
		VoteMessageID:   "vote-msg",
		VoterJid:        voterJid,
		SelectedOptions: options,
		VotedAt:         votedAt,
		ReceivedAt:      votedAt,
	}
}

// SelectedOptions was a PostgreSQL TEXT[] encoded by hand as {a,b}. It is now a
// JSON-serialized slice, so verify it survives the round trip intact.
func TestSelectedOptionsRoundTrip(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	options := []string{"a1b2c3", "d4e5f6"}
	if err := svc.SavePollVote(ctx, vote("poll-1", "5511999@s.whatsapp.net", options, time.Now())); err != nil {
		t.Fatalf("save vote: %v", err)
	}

	results, err := svc.GetPollResults(ctx, "poll-1", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}

	if results.TotalVotes != 1 {
		t.Fatalf("total votes = %d, want 1", results.TotalVotes)
	}

	got := results.Votes[0].SelectedOptions
	if len(got) != 2 || got[0] != "a1b2c3" || got[1] != "d4e5f6" {
		t.Errorf("selected options = %v, want %v", got, options)
	}
}

// The old TEXT[] column defaulted to '{}'. An empty selection must still round
// trip rather than coming back as a one-element slice containing "".
func TestEmptySelectedOptionsRoundTrip(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	if err := svc.SavePollVote(ctx, vote("poll-empty", "5511999@s.whatsapp.net", []string{}, time.Now())); err != nil {
		t.Fatalf("save vote: %v", err)
	}

	results, err := svc.GetPollResults(ctx, "poll-empty", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}

	if got := results.Votes[0].SelectedOptions; len(got) != 0 {
		t.Errorf("selected options = %v, want empty", got)
	}
}

// Replaces the unique_vote_per_poll constraint: re-voting updates in place.
func TestRevoteReplacesPreviousVote(t *testing.T) {
	svc, db := newService(t)
	ctx := context.Background()

	voter := "5511999@s.whatsapp.net"
	first := time.Now().Add(-time.Hour)

	if err := svc.SavePollVote(ctx, vote("poll-1", voter, []string{"option-a"}, first)); err != nil {
		t.Fatalf("save first vote: %v", err)
	}
	if err := svc.SavePollVote(ctx, vote("poll-1", voter, []string{"option-b"}, time.Now())); err != nil {
		t.Fatalf("save second vote: %v", err)
	}

	var count int64
	if err := db.Model(&model.PollVote{}).Where("poll_message_id = ?", "poll-1").Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("row count = %d, want 1 (re-vote should update in place)", count)
	}

	results, err := svc.GetPollResults(ctx, "poll-1", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}
	if got := results.Votes[0].SelectedOptions; len(got) != 1 || got[0] != "option-b" {
		t.Errorf("selected options = %v, want [option-b]", got)
	}
}

func TestGetPollResultsAggregatesAndOrders(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	base := time.Now().Truncate(time.Second)

	// Deliberately saved out of order; results must come back oldest first.
	if err := svc.SavePollVote(ctx, vote("poll-1", "b@s.whatsapp.net", []string{"opt-x"}, base.Add(time.Minute))); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := svc.SavePollVote(ctx, vote("poll-1", "a@s.whatsapp.net", []string{"opt-x", "opt-y"}, base)); err != nil {
		t.Fatalf("save: %v", err)
	}

	results, err := svc.GetPollResults(ctx, "poll-1", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}

	if results.TotalVotes != 2 {
		t.Errorf("total votes = %d, want 2", results.TotalVotes)
	}
	if results.OptionCounts["opt-x"] != 2 {
		t.Errorf("opt-x count = %d, want 2", results.OptionCounts["opt-x"])
	}
	if results.OptionCounts["opt-y"] != 1 {
		t.Errorf("opt-y count = %d, want 1", results.OptionCounts["opt-y"])
	}
	if results.Voters[0].Jid != "a@s.whatsapp.net" {
		t.Errorf("first voter = %q, want a@s.whatsapp.net (ordered by voted_at)", results.Voters[0].Jid)
	}
}

// The phone number is derived from the JID when not supplied.
func TestSavePollVoteDerivesVoterPhone(t *testing.T) {
	svc, _ := newService(t)
	ctx := context.Background()

	if err := svc.SavePollVote(ctx, vote("poll-1", "5511999999999@s.whatsapp.net", []string{"o"}, time.Now())); err != nil {
		t.Fatalf("save vote: %v", err)
	}

	results, err := svc.GetPollResults(ctx, "poll-1", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}
	if got := results.Voters[0].Phone; got != "5511999999999" {
		t.Errorf("voter phone = %q, want 5511999999999", got)
	}
}

func TestGetPollResultsEmptyPoll(t *testing.T) {
	svc, _ := newService(t)

	results, err := svc.GetPollResults(context.Background(), "no-such-poll", "instance-1")
	if err != nil {
		t.Fatalf("get results: %v", err)
	}
	if results.TotalVotes != 0 || len(results.Votes) != 0 || len(results.OptionCounts) != 0 {
		t.Errorf("expected empty results, got %+v", results)
	}
}
