package support

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	db "dtros.panel/backend/database/generated"
	"dtros.panel/backend/internal/auth"
)

const (
	MaxAttachment      = 5 << 20
	maxPerMessage      = 3
	maxAnnouncementLen = 20000
)

// sniff 按内容判断类型，只接受白名单。纯文本须是合法 UTF-8。
func sniff(data []byte) (string, bool) {
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp", true
	}
	t := http.DetectContentType(data)
	switch {
	case t == "image/png", t == "image/jpeg", t == "image/gif", t == "application/pdf":
		return t, true
	// SVG、XML 等标记内容会被识别为纯文本，以 < 开头的一律拒绝。
	case strings.HasPrefix(t, "text/plain") && utf8.Valid(data) && !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")):
		return "text/plain", true
	}
	return "", false
}

// cleanName 只保留安全字符，避免下载响应头注入与路径字符。
func cleanName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if b.Len() >= 100 {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "file"
	}
	return out
}

// Upload 给本人发出的消息追加附件。用户和管理员都只能给自己的消息追加，且限 30 分钟内、每条最多 3 个。
func (s *Service) Upload(ctx context.Context, a auth.Actor, ticket, message ID, name string, data []byte) (Attachment, error) {
	var out Attachment
	if s.store == nil {
		return out, auth.Unavailable
	}
	if len(data) == 0 || len(data) > MaxAttachment {
		return out, auth.Invalid
	}
	media, ok := sniff(data)
	if !ok {
		return out, auth.Invalid
	}
	if a.Admin {
		if err := s.admin.Check(ctx, a, "support.manage"); err != nil {
			return out, err
		}
	}
	key, err := s.store.Put(data)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(data)
	name = cleanName(name)
	err = s.tx(ctx, func(q *db.Queries) error {
		t, err := q.LockTicket(ctx, ticket)
		if err != nil || (!a.Admin && t.UserID != a.ID) {
			return auth.NotFound
		}
		m, err := q.LockMessage(ctx, db.LockMessageParams{ID: message, TicketID: ticket})
		if err != nil {
			return missing(err)
		}
		mine := (a.Admin && m.AdminID == a.ID) || (!a.Admin && m.UserID == a.ID)
		if !mine {
			return auth.NotFound
		}
		if !m.Fresh || m.Attached >= maxPerMessage || t.State == "closed" {
			return auth.Conflict
		}
		id, err := q.AddAttachment(ctx, db.AddAttachmentParams{MessageID: m.ID, ObjectKey: key, SizeBytes: int64(len(data)), MediaType: media, Filename: name, Sha256: sum[:]})
		out = Attachment{ID: id, MessageID: m.ID, Size: int64(len(data)), MediaType: media, Filename: name}
		return err
	})
	if err != nil {
		_ = s.store.Delete(key)
	}
	return out, err
}

type File struct {
	Body      io.ReadCloser
	Size      int64
	MediaType string
	Filename  string
}

// Download 打开附件。用户只能读取本人工单中非内部消息的附件。
func (s *Service) Download(ctx context.Context, a auth.Actor, ticket, id ID) (File, error) {
	if s.store == nil {
		return File{}, auth.Unavailable
	}
	if a.Admin {
		if err := s.admin.Check(ctx, a, "support.manage"); err != nil {
			return File{}, err
		}
	}
	f, err := s.q.FindAttachment(ctx, db.FindAttachmentParams{ID: id, TicketID: ticket})
	if err != nil || (!a.Admin && (f.OwnerID != a.ID || f.Internal)) {
		return File{}, auth.NotFound
	}
	r, err := s.store.Open(f.ObjectKey)
	if err != nil {
		return File{}, err
	}
	return File{r, f.SizeBytes, f.MediaType, f.Filename}, nil
}

type NewAnnouncement struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Pinned bool   `json:"pinned"`
}

func (s *Service) AddAnnouncement(ctx context.Context, a auth.Actor, proof auth.Approval, n NewAnnouncement) (ID, error) {
	var id ID
	if !text(n.Title, 120) || strings.ContainsAny(n.Title, "\r\n") || !text(n.Body, maxAnnouncementLen) {
		return id, auth.Invalid
	}
	err := s.admin.Manage(ctx, a, proof, "content.manage", "announcement.create", func(q *db.Queries) (string, error) {
		var err error
		id, err = q.AddAnnouncement(ctx, db.AddAnnouncementParams{AdminID: a.ID, Title: n.Title, Body: n.Body, Pinned: n.Pinned})
		return id.String(), err
	})
	return id, err
}

// Publish 发布草稿，可设到期时间。已发布的公告不能再次发布，撤回后需新建。
func (s *Service) Publish(ctx context.Context, a auth.Actor, proof auth.Approval, id ID, expires pgtype.Timestamptz) error {
	if expires.Valid && !expires.Time.After(time.Now()) {
		return auth.Invalid
	}
	return s.admin.Manage(ctx, a, proof, "content.manage", "announcement.publish", func(q *db.Queries) (string, error) {
		n, err := q.LockAnnouncement(ctx, id)
		if err != nil {
			return "", missing(err)
		}
		if n.PublishedAt.Valid {
			return "", auth.Conflict
		}
		return id.String(), q.PublishAnnouncement(ctx, db.PublishAnnouncementParams{ID: id, ExpiresAt: expires})
	})
}

func (s *Service) Withdraw(ctx context.Context, a auth.Actor, proof auth.Approval, id ID) error {
	return s.admin.Manage(ctx, a, proof, "content.manage", "announcement.withdraw", func(q *db.Queries) (string, error) {
		if _, err := q.LockAnnouncement(ctx, id); err != nil {
			return "", missing(err)
		}
		// 未发布或已到期的公告不能撤回。
		n, err := q.WithdrawAnnouncement(ctx, id)
		if err == nil && n == 0 {
			err = auth.Conflict
		}
		return id.String(), err
	})
}

func (s *Service) AdminAnnouncements(ctx context.Context, a auth.Actor, cursor ID) ([]db.Announcement, error) {
	if err := s.admin.Check(ctx, a, "content.manage"); err != nil {
		return nil, err
	}
	return s.q.AdminAnnouncements(ctx, cursor)
}

func (s *Service) Announcements(ctx context.Context) ([]db.LiveAnnouncementsRow, error) {
	return s.q.LiveAnnouncements(ctx)
}
