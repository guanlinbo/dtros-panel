package queue

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"dtros.panel/backend/internal/platform/keys"
)

type MailArgs struct {
	Sealed []byte `json:"sealed"`
}

func (MailArgs) Kind() string { return "identity_email" }

type message struct {
	Address, Purpose, Code string
	Expires                time.Time
}

type Outbox struct {
	ring *keys.Ring
	jobs *river.Client[pgx.Tx]
}

func NewOutbox(pool *pgxpool.Pool, ring *keys.Ring) (*Outbox, error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return nil, err
	}
	return &Outbox{ring, client}, nil
}

func (o *Outbox) Enqueue(ctx context.Context, tx pgx.Tx, email, purpose, code string) error {
	raw, err := json.Marshal(message{email, purpose, code, time.Now().Add(10 * time.Minute)})
	if err != nil {
		return err
	}
	sealed, err := o.ring.Seal("identity_email", raw)
	if err != nil {
		return err
	}
	_, err = o.jobs.InsertTx(ctx, tx, MailArgs{sealed}, &river.InsertOpts{MaxAttempts: 5})
	return err
}

type Sender interface {
	Send(context.Context, string, string, string) error
}

type MailWorker struct {
	river.WorkerDefaults[MailArgs]
	Ring   *keys.Ring
	Sender Sender
}

func (w *MailWorker) Work(ctx context.Context, job *river.Job[MailArgs]) error {
	raw, err := w.Ring.Open("identity_email", job.Args.Sealed)
	if err != nil {
		return errors.New("mail decryption failed")
	}
	var msg message
	if json.Unmarshal(raw, &msg) != nil {
		return errors.New("invalid mail payload")
	}
	if !time.Now().Before(msg.Expires) {
		return nil
	}
	if w.Sender.Send(ctx, msg.Address, msg.Purpose, msg.Code) != nil {
		return errors.New("SMTP delivery failed")
	}
	return nil
}
