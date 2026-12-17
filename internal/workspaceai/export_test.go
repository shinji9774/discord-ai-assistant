package workspaceai

var PendingItem = pendingItem

type (
	Session = session
	Source  = source
)

var NewTools = newTools

func NewSession(userID string, isStaff bool) *session {
	return &session{userID: userID, isStaff: isStaff}
}

func (s *session) Proposal() *Proposal  { return s.proposal }
func (s *session) Confirmation() string { return s.confirmation }
func (s *session) Denied() bool         { return s.denied }
func (s *session) Read() []Source       { return s.read }

const (
	MaxPageChars    = maxPageChars
	TruncatedNotice = truncatedNotice
)
