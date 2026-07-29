package poll_service

import (
	"context"
	"fmt"
	"strings"
	"time"

	logger_wrapper "github.com/evolution-foundation/evolution-go/pkg/logger"
	"github.com/evolution-foundation/evolution-go/pkg/poll/model"
	"github.com/google/uuid"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PollService define a interface para gerenciamento de votos de enquetes
type PollService interface {
	// SavePollVote salva um voto de enquete no banco de dados
	SavePollVote(ctx context.Context, vote *model.PollVote) error

	// GetPollResults retorna os resultados de uma enquete
	GetPollResults(ctx context.Context, pollMessageID string, instanceID string) (*model.PollResults, error)
}

type pollService struct {
	db            *gorm.DB
	loggerWrapper *logger_wrapper.LoggerManager
}

// NewPollService cria uma nova instância do serviço de polls.
//
// The poll_votes schema is owned by the shared AutoMigrate in main, so
// construction performs no I/O: it cannot fail, and it cannot panic on a nil
// handle the way the previous hand-rolled CREATE TABLE did.
func NewPollService(db *gorm.DB, loggerWrapper *logger_wrapper.LoggerManager) PollService {
	return &pollService{
		db:            db,
		loggerWrapper: loggerWrapper,
	}
}

// SavePollVote salva um voto de enquete no banco de dados (NÃO-INVASIVO)
func (s *pollService) SavePollVote(ctx context.Context, vote *model.PollVote) error {
	// Log seguro - não expõe dados sensíveis
	s.loggerWrapper.GetLogger("poll-service").LogInfo("[POLL] Saving vote for poll %s from %s", vote.PollMessageID, vote.VoterJid)

	// Extrair telefone do JID de forma segura
	if vote.VoterPhone == "" && strings.Contains(vote.VoterJid, "@") {
		phone := strings.Split(vote.VoterJid, "@")[0]
		vote.VoterPhone = phone
	}

	// Garantir ID único
	if vote.ID == "" {
		vote.ID = uuid.New().String()
	}

	// Um voto por votante por enquete: o mais recente substitui o anterior.
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "poll_message_id"}, {Name: "voter_jid"}},
		DoUpdates: clause.AssignmentColumns([]string{"selected_options", "voted_at", "received_at"}),
	}).Create(vote).Error

	if err != nil {
		s.loggerWrapper.GetLogger("poll-service").LogError("[POLL] Failed to save vote: %v", err)
		return fmt.Errorf("failed to save poll vote: %w", err)
	}

	s.loggerWrapper.GetLogger("poll-service").LogInfo("[POLL] Vote saved successfully for poll %s", vote.PollMessageID)
	return nil
}

// GetPollResults retorna os resultados agregados de uma enquete
func (s *pollService) GetPollResults(ctx context.Context, pollMessageID string, instanceID string) (*model.PollResults, error) {
	s.loggerWrapper.GetLogger("poll-service").LogInfo("[POLL] Fetching results for poll %s", pollMessageID)

	var votes []model.PollVote
	err := s.db.WithContext(ctx).
		Where("poll_message_id = ? AND instance_id = ?", pollMessageID, instanceID).
		Order("voted_at ASC").
		Find(&votes).Error
	if err != nil {
		s.loggerWrapper.GetLogger("poll-service").LogError("[POLL] Failed to query votes: %v", err)
		return nil, fmt.Errorf("failed to query poll votes: %w", err)
	}

	// Verificar se há votos antes de construir resultado
	if len(votes) == 0 {
		s.loggerWrapper.GetLogger("poll-service").LogInfo("[POLL] No votes found for poll %s", pollMessageID)
		return &model.PollResults{
			PollMessageID: pollMessageID,
			PollChatJid:   "",
			TotalVotes:    0,
			Votes:         []model.PollVote{},
			OptionCounts:  make(map[string]int),
			Voters:        []model.VoterInfo{},
		}, nil
	}

	optionCounts := make(map[string]int)
	voters := make([]model.VoterInfo, len(votes))

	for i, vote := range votes {
		// Contar opções
		for _, option := range vote.SelectedOptions {
			optionCounts[option]++
		}

		// Construir informações dos votantes
		voters[i] = model.VoterInfo{
			Jid:             vote.VoterJid,
			Phone:           vote.VoterPhone,
			Name:            vote.VoterName,
			SelectedOptions: vote.SelectedOptions,
			VotedAt:         vote.VotedAt,
		}
	}

	results := &model.PollResults{
		PollMessageID: pollMessageID,
		PollChatJid:   votes[0].PollChatJid,
		TotalVotes:    len(votes),
		Votes:         votes,
		OptionCounts:  optionCounts,
		Voters:        voters,
	}

	s.loggerWrapper.GetLogger("poll-service").LogInfo("[POLL] Found %d votes for poll %s", len(votes), pollMessageID)
	return results, nil
}

// BuildPollVoteFromEvent constrói um model.PollVote a partir de eventos do WhatsApp (HELPER SEGURO)
// NOTA: Espera que voteInfo já tenha passado pelo JID swap (Sender = número real)
func BuildPollVoteFromEvent(
	pollInfo *types.MessageInfo,
	voteInfo *types.MessageInfo,
	decryptedVote *waProto.PollVoteMessage,
	companyID string,
	instanceID string,
) *model.PollVote {
	// Extrair opções selecionadas (hashes SHA-256)
	selectedOptions := make([]string, len(decryptedVote.SelectedOptions))
	for i, option := range decryptedVote.SelectedOptions {
		selectedOptions[i] = fmt.Sprintf("%x", option) // Converte bytes para hex
	}

	// Extrair telefone do votante
	// NOTA: O JID swap já foi feito antes de chegar aqui!
	// Se havia LID+WhatsApp, o Sender JÁ É o número real (@s.whatsapp.net) e SenderAlt é o LID
	voterPhone := voteInfo.Sender.User
	voterJid := voteInfo.Sender.String()

	fmt.Printf("[POLL DEBUG] ==========================================\n")
	fmt.Printf("[POLL DEBUG] Voter JID: %s\n", voterJid)
	fmt.Printf("[POLL DEBUG] Sender.Server: %s\n", voteInfo.Sender.Server)
	fmt.Printf("[POLL DEBUG] Sender.User: %s\n", voteInfo.Sender.User)
	fmt.Printf("[POLL DEBUG] FINAL voterPhone: %s\n", voterPhone)
	fmt.Printf("[POLL DEBUG] ==========================================\n")

	return &model.PollVote{
		ID:              uuid.New().String(),
		CompanyID:       companyID,
		InstanceID:      instanceID,
		PollMessageID:   pollInfo.ID,
		PollChatJid:     pollInfo.Chat.String(),
		VoteMessageID:   voteInfo.ID,
		VoterJid:        voteInfo.Sender.String(),
		VoterPhone:      voterPhone,
		VoterName:       voteInfo.PushName,
		SelectedOptions: selectedOptions,
		VotedAt:         voteInfo.Timestamp,
		ReceivedAt:      time.Now(),
	}
}
