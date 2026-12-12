package usecase

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

// TikTokLeadUsecase turns a webhook delivery into stored leads. Parsing is
// deliberately forgiving: anything unrecognised is still stored raw.
type TikTokLeadUsecase struct {
	repo domain.TikTokLeadRepository
	// AfterIngest, when set, is told how many stored leads in a delivery carry
	// neither name nor phone (an id-only payload), so they can be completed from
	// the download API. It must not block.
	AfterIngest func(unreadable int)
	// Notifier, when set, hears about newly stored leads that have a name or
	// phone (id-only ones are announced once they are filled in).
	Notifier LeadNotifier
}

// LeadNotifier tells staff outside the CMS. Both methods must return quickly and
// never fail the caller: a lost notification must not lose a lead.
type LeadNotifier interface {
	NewLeads(leads []domain.TikTokLead)
	Alert(text string)
}

// notifyReadable announces leads that carry something staff can act on.
func notifyReadable(n LeadNotifier, leads []domain.TikTokLead) {
	if n == nil {
		return
	}
	var ready []domain.TikTokLead
	for _, l := range leads {
		if l.Name != "" || l.Phone != "" {
			ready = append(ready, l)
		}
	}
	if len(ready) > 0 {
		n.NewLeads(ready)
	}
}

func NewTikTokLeadUsecase(repo domain.TikTokLeadRepository) *TikTokLeadUsecase {
	return &TikTokLeadUsecase{repo: repo}
}

// Ingest stores every lead in an already authenticated delivery.
func (u *TikTokLeadUsecase) Ingest(ctx context.Context, body []byte) error {
	leads := parseTikTokDelivery(body, time.Now().UTC())
	stored, err := u.repo.InsertIgnore(ctx, leads)
	if err != nil {
		return err
	}
	inserted := len(stored)
	notifyReadable(u.Notifier, stored)
	// IDs and timestamps only: names and phone numbers stay out of the logs.
	for _, l := range leads {
		log.Printf("tiktok lead: id=%q form=%q created=%v", l.TikTokLeadID, l.FormPageID, l.LeadCreatedAt)
	}
	log.Printf("tiktok delivery: leads=%d new=%d shape=%s", len(leads), inserted, payloadShape(body))
	if u.AfterIngest != nil {
		unreadable := 0
		for _, l := range leads {
			if l.Name == "" && l.Phone == "" {
				unreadable++
			}
		}
		if unreadable > 0 {
			u.AfterIngest(unreadable)
		}
	}
	return nil
}

func parseTikTokDelivery(body []byte, now time.Time) []domain.TikTokLead {
	root, ok := decodeObject(body)
	if !ok {
		raw, _ := json.Marshal(map[string]string{"unparsed_body": string(body)})
		return []domain.TikTokLead{unidentifiedLead(body, raw, now)}
	}

	entries, batched := root["entry"].([]any)
	if !batched || len(entries) == 0 {
		return []domain.TikTokLead{parseTikTokEntry(root, body, body, now)}
	}

	leads := make([]domain.TikTokLead, 0, len(entries))
	for _, item := range entries {
		// Keep the envelope but only this entry, so each row is self-contained.
		single := map[string]any{}
		for k, v := range root {
			single[k] = v
		}
		single["entry"] = []any{item}
		raw, _ := json.Marshal(single)

		entry, _ := item.(map[string]any)
		itemJSON, _ := json.Marshal(item)
		leads = append(leads, parseTikTokEntry(entry, itemJSON, raw, now))
	}
	return leads
}

// parseTikTokEntry reads one lead. identity is hashed into a stand-in ID when
// the entry carries none, so retries of it still deduplicate.
func parseTikTokEntry(entry map[string]any, identity, raw []byte, now time.Time) domain.TikTokLead {
	fields := normalizeKeys(entry)
	lead := unidentifiedLead(identity, raw, now)

	// Lead API shape: {"meta_data": {lead_id, page_id, ...}, "lead_data": {...}}.
	// Fold meta_data into the flat fields; lead_data becomes the answers.
	if meta, ok := fields["metadata"].(map[string]any); ok {
		for k, v := range normalizeKeys(meta) {
			if _, taken := fields[k]; !taken {
				fields[k] = v
			}
		}
	}

	if id := firstText(fields, "leadid", "id"); id != "" {
		lead.TikTokLeadID = id
	}
	lead.FormPageID = firstText(fields, "pageid", "formid")
	lead.Source = firstText(fields, "leadsource", "source")
	if t, ok := parseLeadTime(firstText(fields, "createtime", "createdtime")); ok {
		lead.LeadCreatedAt = &t
	}

	// Answers arrive as changes[{field, value}]; fall back to flat keys.
	type answer struct{ field, value string }
	var answers []answer
	if data, ok := fields["leaddata"].(map[string]any); ok {
		keys := make([]string, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			answers = append(answers, answer{k, textOf(data[k])})
		}
	}
	if changes, ok := fields["changes"].([]any); ok {
		for _, item := range changes {
			if change, ok := item.(map[string]any); ok {
				c := normalizeKeys(change)
				answers = append(answers, answer{firstText(c, "field", "name", "key"), textOf(c["value"])})
			}
		}
	}

	var custom []answer
	for _, a := range answers {
		switch normalizeKey(a.field) {
		case "name", "fullname":
			lead.Name = a.value
		case "phonenumber", "phone":
			lead.Phone = a.value
		case "city":
			lead.City = a.value
		case "email", "gender", "address", "scheduledtime", "country", "province",
			"provincestate", "state", "firstname", "surname", "lastname", "birthday", "zipcode", "tiktok":
		default:
			custom = append(custom, a)
		}
	}
	if lead.Name == "" {
		lead.Name = firstText(fields, "name", "fullname")
	}
	if lead.Phone == "" {
		lead.Phone = firstText(fields, "phonenumber", "phone")
	}

	// The size question has no fixed field name: match the question or the
	// answer, else take the only custom question there is.
	for _, a := range custom {
		q := strings.ToLower(a.field)
		if strings.Contains(q, "kích thước") || strings.Contains(q, "size") || sizeAnswerPattern.MatchString(a.value) {
			lead.SizeAnswer = a.value
			break
		}
	}
	if lead.SizeAnswer == "" && len(custom) == 1 {
		lead.SizeAnswer = custom[0].value
	}
	return lead
}

// parseLeadTime reads a unix timestamp or "2006-01-02 15:04:05(UTC+00:00)" (UTC).
func parseLeadTime(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil && secs > 0 {
		return time.Unix(secs, 0).UTC(), true
	}
	if i := strings.Index(v, "("); i > 0 {
		v = strings.TrimSpace(v[:i])
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", v, time.UTC); err == nil {
		return t, true
	}
	return time.Time{}, false
}

var sizeAnswerPattern = regexp.MustCompile(`(?i)\d{2,3}\s*[x×]\s*\d{2,3}|tư vấn thêm`)

func unidentifiedLead(identity, raw []byte, now time.Time) domain.TikTokLead {
	sum := sha256.Sum256(identity)
	return domain.TikTokLead{
		ID:           uuid.New().String(),
		TikTokLeadID: "unidentified-" + hex.EncodeToString(sum[:16]),
		RawPayload:   raw,
		ReceivedAt:   now,
	}
}

// decodeObject keeps numbers as written: TikTok IDs exceed float64 precision.
func decodeObject(body []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil || !json.Valid(body) {
		return nil, false
	}
	return m, true
}

// normalizeKey makes page_id, PageID and pageId equivalent.
func normalizeKey(k string) string {
	return strings.ToLower(strings.NewReplacer("_", "", " ", "", "-", "").Replace(k))
}

func normalizeKeys(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[normalizeKey(k)] = v
	}
	return out
}

func textOf(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return t.String()
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func firstText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := textOf(m[k]); s != "" {
			return s
		}
	}
	return ""
}

const (
	maxTikTokLeadNote   = 2000
	defaultTikTokLimit  = 500
	maxTikTokLeadsLimit = 1000
)

// ListLeads returns leads newest first; status "" means all of them.
func (u *TikTokLeadUsecase) ListLeads(ctx context.Context, status string, limit int) ([]domain.TikTokLead, error) {
	if status != "" && !domain.ValidTikTokLeadStatus(status) {
		return nil, domain.ErrInvalidInput
	}
	if limit <= 0 {
		limit = defaultTikTokLimit
	}
	if limit > maxTikTokLeadsLimit {
		limit = maxTikTokLeadsLimit
	}
	return u.repo.List(ctx, status, limit)
}

func (u *TikTokLeadUsecase) GetLead(ctx context.Context, id string) (domain.TikTokLead, error) {
	if _, err := uuid.Parse(id); err != nil {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	return u.repo.Get(ctx, id)
}

// UpdateLead sets the follow-up status and/or note; at least one must be given.
func (u *TikTokLeadUsecase) UpdateLead(ctx context.Context, id string, status, note *string) (domain.TikTokLead, error) {
	if _, err := uuid.Parse(id); err != nil {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	if status == nil && note == nil {
		return domain.TikTokLead{}, domain.ErrInvalidInput
	}
	if status != nil && !domain.ValidTikTokLeadStatus(*status) {
		return domain.TikTokLead{}, domain.ErrInvalidInput
	}
	if note != nil {
		trimmed := strings.TrimSpace(*note)
		if len([]rune(trimmed)) > maxTikTokLeadNote {
			return domain.TikTokLead{}, domain.ErrInvalidInput
		}
		note = &trimmed
	}
	return u.repo.Update(ctx, id, status, note)
}

// DeleteLead removes a lead permanently. No audit row is written: it would
// keep the very personal data the deletion is meant to remove.
func (u *TikTokLeadUsecase) DeleteLead(ctx context.Context, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return domain.ErrNotFound
	}
	if err := u.repo.Delete(ctx, id); err != nil {
		return err
	}
	log.Printf("tiktok lead deleted: id=%q", id)
	return nil
}
