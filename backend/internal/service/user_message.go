package service

import (
	"context"
	"errors"
	"time"
)

var (
	ErrMessageNotFound = errors.New("message thread or recipient not found")
	ErrMessageConflict = errors.New("message request already used")
)

const (
	MessageTitleLimit = 100
	MessageBodyLimit  = 4000
	MessagePageSize   = 30
)

// MessageActor is derived exclusively from the authenticated session.
type MessageActor struct {
	ID    int64
	Admin bool
}

type MessageRecipient struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Username string `json:"username"`
}

type MessageThread struct {
	ID            int64             `json:"id"`
	Title         string            `json:"title"`
	User          *MessageRecipient `json:"user,omitempty"` // admin inbox only
	LastMessageID int64             `json:"last_message_id"`
	UpdatedAt     time.Time         `json:"updated_at"`
	Unread        int               `json:"unread"`
}

type ThreadPage struct {
	Items   []MessageThread `json:"items"`
	HasMore bool            `json:"has_more"`
}

type ThreadMessage struct {
	ID        int64      `json:"id"`
	FromAdmin bool       `json:"from_admin"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

type MessagePage struct {
	Thread  MessageThread   `json:"thread"`
	Items   []ThreadMessage `json:"items"`
	HasMore bool            `json:"has_more"`
}

type MessageUnread struct {
	Count    int   `json:"count"`
	LatestID int64 `json:"latest_id"`
	ThreadID int64 `json:"thread_id"`
}

type MessageSent struct {
	ThreadID int64 `json:"thread_id"`
	ID       int64 `json:"id"`
}

type UserMessageRepository interface {
	// List orders by last_message_id descending. Zero filter/cursor means unset.
	List(ctx context.Context, actor MessageActor, userID, before int64) (*ThreadPage, error)
	Unread(ctx context.Context, actor MessageActor) (*MessageUnread, error)
	// Detail returns the newest page before the exclusive message ID, oldest first.
	Detail(ctx context.Context, actor MessageActor, threadID, before int64) (*MessagePage, error)
	Create(ctx context.Context, actor MessageActor, userID int64, title, body, requestID string) (*MessageSent, error)
	Reply(ctx context.Context, actor MessageActor, threadID int64, body, requestID string) (*MessageSent, error)
	MarkRead(ctx context.Context, actor MessageActor, threadID int64, messageIDs []int64) error
}
