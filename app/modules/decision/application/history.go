package application

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// HistoryCursorStart requests keyset pagination from the very first row without running COUNT(*).
const HistoryCursorStart = "start"

// HistoryCursor is the decoded keyset position of a stored decision (created_at, id).
type HistoryCursor struct {
	CreatedAt time.Time
	ID        string
}

// EncodeHistoryCursor encodes a keyset cursor as an opaque base64url token.
func EncodeHistoryCursor(createdAt time.Time, id string) string {
	raw := strconv.FormatInt(createdAt.UTC().UnixNano(), 10) + ":" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeHistoryCursor decodes an opaque cursor. HistoryCursorStart yields (zero, false, nil)
// meaning "cursor mode from the beginning".
func DecodeHistoryCursor(token string) (HistoryCursor, bool, error) {
	if token == "" {
		return HistoryCursor{}, false, nil
	}
	if token == HistoryCursorStart {
		return HistoryCursor{}, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return HistoryCursor{}, false, fmt.Errorf("invalid cursor")
	}
	tsPart, idPart, ok := strings.Cut(string(raw), ":")
	if !ok || !uuidPattern.MatchString(idPart) {
		return HistoryCursor{}, false, fmt.Errorf("invalid cursor")
	}
	nanos, err := strconv.ParseInt(tsPart, 10, 64)
	if err != nil {
		return HistoryCursor{}, false, fmt.Errorf("invalid cursor")
	}
	return HistoryCursor{CreatedAt: time.Unix(0, nanos).UTC(), ID: idPart}, true, nil
}

// Paging bounds of the decision history, the same as every list in the API.
const (
	DefaultPerPage = 20
	MaxPerPage     = 100
	MaxPage        = 10000
)

// HistoryFilter selects stored decisions for the audit search (RF-022). Empty fields do not
// filter. From is inclusive and To is exclusive.
type HistoryFilter struct {
	ApplicationID   string
	ProductCode     string
	FinalDecision   string
	PolicyVersionID string
	// ClientID restricts results to one caller (used by GET /api/v1/decisions for API_CONSUMER).
	ClientID string
	// AllowedProducts restricts results to a scoped API client's permitted products (nil = unscoped).
	AllowedProducts []string
	From, To        *time.Time
	Cursor          string
	Page            int
	PerPage         int
}

// DecisionSummary is a stored decision without the applicant's input and without the trace:
// who and what was decided, with which policy version, and the result. The full trace of one
// decision is `GET /decisions/{decision_id}`.
type DecisionSummary struct {
	ID            string
	CreatedAt     time.Time
	ApplicationID string
	ProductCode   string
	Policy        PolicyRef
	FinalDecision string
	RiskGrade     string // empty when RAC rejected before scoring
	TotalScore    string // empty unless scored
	ReasonCodes   []string
}

// HistoryPage is one page of decision summaries, newest first.
type HistoryPage struct {
	Items      []DecisionSummary
	Total      int64
	Page       int
	PerPage    int
	NextCursor string
	CursorMode bool
}

// HistoryReader reads stored decisions.
type HistoryReader interface {
	Search(ctx context.Context, f HistoryFilter) (items []DecisionSummary, total int64, nextCursor string, err error)
}

// HistoryService searches the stored decisions for an auditor. It only reads.
type HistoryService struct {
	reader HistoryReader
}

func NewHistoryService(reader HistoryReader) *HistoryService { return &HistoryService{reader: reader} }

var finalDecisions = map[string]bool{"APPROVE": true, "REFER": true, "REJECT": true}

// Validate checks the filter and returns an *InputError that lists every problem, or nil.
func (f HistoryFilter) Validate() error {
	var issues []Issue
	add := func(field, issue string) { issues = append(issues, Issue{Field: field, Issue: issue}) }
	if f.ApplicationID != "" && !applicationIDPattern.MatchString(f.ApplicationID) {
		add("application_id", "invalid_format")
	}
	if f.ProductCode != "" && !productCodePattern.MatchString(f.ProductCode) {
		add("product_code", "invalid_format")
	}
	if f.FinalDecision != "" && !finalDecisions[f.FinalDecision] {
		add("final_decision", "invalid_value")
	}
	if f.PolicyVersionID != "" && !uuidPattern.MatchString(f.PolicyVersionID) {
		add("policy_version_id", "invalid_format")
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		add("to", "must_be_after_from")
	}
	if f.Cursor != "" {
		if _, _, err := DecodeHistoryCursor(f.Cursor); err != nil {
			add("cursor", "invalid_format")
		}
	}
	if f.Page > MaxPage {
		add("page", "must_be_between_1_and_10000")
	}
	if f.PerPage > MaxPerPage {
		add("per_page", "must_be_between_1_and_100")
	}
	if len(issues) > 0 {
		return &InputError{Issues: issues}
	}
	return nil
}

// Decisions returns a page of decision summaries, newest first.
func (s *HistoryService) Decisions(ctx context.Context, f HistoryFilter) (HistoryPage, error) {
	if err := f.Validate(); err != nil {
		return HistoryPage{}, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = DefaultPerPage
	}
	items, total, nextCursor, err := s.reader.Search(ctx, f)
	if err != nil {
		return HistoryPage{}, err
	}
	return HistoryPage{
		Items: items, Total: total, Page: f.Page, PerPage: f.PerPage,
		NextCursor: nextCursor, CursorMode: f.Cursor != "",
	}, nil
}
