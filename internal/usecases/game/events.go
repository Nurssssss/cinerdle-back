package game

import (
	"cinerdle-back/internal/domain"
	"time"

	"github.com/gofrs/uuid"
)

// Event это сообщение игроку. События неизменяемы: их можно читать без блокировок.
type Event interface{ event() }

type (
	Hello struct {
		User      domain.User
		Searching bool
		Game      *Snapshot
		// LastResult это итог игры, закончившейся, пока игрок был без связи.
		LastResult *GameEnded
		Invite     *Invite // действующее приглашение игрока
	}
	SearchStarted   struct{}
	SearchCancelled struct{}
	InviteCreated   struct{ Invite Invite }
	InviteCancelled struct{ Reason InviteEnd }
	GameStarted     struct{ Game Snapshot }
	TurnUpdate      struct {
		Game Snapshot
		Kind TurnKind
	}
	MoveRejected struct {
		Reason  RejectReason
		Movie   *domain.Movie
		Message string
	}
	HintRevealed struct {
		Hint
		HintsLeft int
	}
	PageWarning  struct{ WarningsLeft int }
	PlayerStatus struct {
		PlayerID  uuid.UUID
		Connected bool
	}
	GameEnded struct {
		WinnerID uuid.NullUUID
		Reason   domain.EndReason
		Game     Snapshot
		Ratings  []domain.RatingChange // пусто, если рейтинг не менялся
	}
	Error struct {
		Code    ErrorCode
		Message string
	}
)

func (Hello) event()           {}
func (SearchStarted) event()   {}
func (SearchCancelled) event() {}
func (InviteCreated) event()   {}
func (InviteCancelled) event() {}
func (GameStarted) event()     {}
func (TurnUpdate) event()      {}
func (MoveRejected) event()    {}
func (HintRevealed) event()    {}
func (PageWarning) event()     {}
func (PlayerStatus) event()    {}
func (GameEnded) event()       {}
func (Error) event()           {}

// Invite это приглашение сыграть по ссылке.
type Invite struct {
	Code      string
	ExpiresIn time.Duration
}

type InviteEnd string

const (
	InviteWithdrawn InviteEnd = "cancelled"
	InviteExpired   InviteEnd = "expired"
)

type TurnKind string

const (
	TurnMove  TurnKind = "move"
	TurnSkip  TurnKind = "skip"
	TurnTime  TurnKind = "time"  // ход продлён
	TurnBlock TurnKind = "block" // ходящему закрыт человек
)

type RejectReason string

const (
	RejectNotConnected RejectReason = "not_connected"
	RejectAlreadyUsed  RejectReason = "already_used"
	RejectNotFound     RejectReason = "movie_not_found"
	RejectCheckFailed  RejectReason = "check_failed"
	RejectLinksUsedUp  RejectReason = "links_used_up" // среди общих людей есть исчерпавший предел
	RejectBlocked      RejectReason = "blocked"       // среди общих людей есть закрытый соперником
)

type ErrorCode string

const (
	CodeNotYourTurn      ErrorCode = "not_your_turn"
	CodeNoGame           ErrorCode = "no_game"
	CodeNoSkips          ErrorCode = "no_skips"
	CodeNoHints          ErrorCode = "no_hints"
	CodeNoTime           ErrorCode = "no_time"
	CodeNoBlocks         ErrorCode = "no_blocks"
	CodeBlockUnavailable ErrorCode = "block_unavailable"
	CodeAlreadyInGame    ErrorCode = "already_in_game"
	CodeBadMessage       ErrorCode = "bad_message"
	CodeRateLimited      ErrorCode = "rate_limited"

	CodeInviteNotFound ErrorCode = "invite_not_found"
	CodeInviteBusy     ErrorCode = "invite_busy"
	CodeInviteAway     ErrorCode = "invite_away"
	CodeOwnInvite      ErrorCode = "own_invite"
)

// Hint это люди фильма, показанные игроку по его подсказке.
type Hint struct {
	MovieID int
	Persons []domain.Person
}

// Snapshot это состояние игры на момент отправки, каким его видит один игрок.
type Snapshot struct {
	SessionID      uuid.UUID
	Players        [2]PlayerView
	CurrentTurn    uuid.UUID
	StartsIn       time.Duration // сколько осталось до начала; 0: игра идёт
	TurnRemaining  time.Duration
	TurnDuration   time.Duration
	Chain          []ChainItem
	MoveChecking   bool           // фильм получателя сейчас проверяется
	Hint           *Hint          // подсказка получателя к текущему фильму
	Blocked        *domain.Person // кто закрыт в текущем ходе
	BlockRemaining time.Duration  // сколько ещё получатель может поставить блок
	// Уход со страницы, тоже только про получателя.
	PageWarningsLeft int
	PageReturnIn     *time.Duration // nil: не уходил
}

type PlayerView struct {
	ID         uuid.UUID
	Nickname   string
	Rating     int // на начало партии
	HintsLeft  int
	TimeLeft   int
	SkipsLeft  int
	BlocksLeft int
	Connected  bool
}

type ChainItem struct {
	Movie    domain.Movie
	PlayerID uuid.NullUUID // пусто у стартового фильма
	Links    []Link
}

// Link это человек, связавший два фильма.
type Link struct {
	domain.Person
	Uses int // в скольких ходах партии он уже был связью, считая этот
}
