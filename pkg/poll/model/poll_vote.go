package model

import "time"

// PollVote representa um voto em uma enquete do WhatsApp.
//
// The (poll_message_id, voter_jid) unique index carries what used to be the
// hand-written unique_vote_per_poll constraint, and is what the upsert in
// SavePollVote conflicts on. SelectedOptions is a string slice persisted as
// JSON, replacing the PostgreSQL TEXT[] column and its manual {a,b} encoding.
type PollVote struct {
	ID              string    `json:"id" gorm:"primaryKey"`
	CompanyID       string    `json:"companyId" gorm:"index"`
	InstanceID      string    `json:"instanceId" gorm:"index"`
	PollMessageID   string    `json:"pollMessageId" gorm:"index;uniqueIndex:idx_poll_votes_unique_vote"`
	PollChatJid     string    `json:"pollChatJid" gorm:"index"`
	VoteMessageID   string    `json:"voteMessageId"`
	VoterJid        string    `json:"voterJid" gorm:"index;uniqueIndex:idx_poll_votes_unique_vote"`
	VoterPhone      string    `json:"voterPhone,omitempty"`
	VoterName       string    `json:"voterName,omitempty"`
	SelectedOptions []string  `json:"selectedOptions" gorm:"serializer:json"` // SHA-256 hashes
	VotedAt         time.Time `json:"votedAt"`
	ReceivedAt      time.Time `json:"receivedAt"`
}

// TableName keeps the table named poll_votes, matching the previous schema.
func (PollVote) TableName() string {
	return "poll_votes"
}

// PollResults representa os resultados agregados de uma enquete
type PollResults struct {
	PollMessageID string         `json:"pollMessageId"`
	PollChatJid   string         `json:"pollChatJid"`
	TotalVotes    int            `json:"totalVotes"`
	Votes         []PollVote     `json:"votes"`
	OptionCounts  map[string]int `json:"optionCounts"` // hash -> count
	Voters        []VoterInfo    `json:"voters"`
}

// VoterInfo representa informações de um votante
type VoterInfo struct {
	Jid             string    `json:"jid"`
	Phone           string    `json:"phone,omitempty"`
	Name            string    `json:"name,omitempty"`
	SelectedOptions []string  `json:"selectedOptions"`
	VotedAt         time.Time `json:"votedAt"`
}
