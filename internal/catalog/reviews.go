package catalog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/store"
	"github.com/rmunoz/bookshelf/internal/store/db"
	"github.com/rmunoz/bookshelf/internal/store/dbtype"
)

// A review brings a chapter back some time after it was read: a few questions,
// asked in a Claude session. Like notes it is usage, not catalog.

// Outcome says how well a question, or a whole quiz, was answered.
type Outcome string

// Outcomes.
const (
	OutcomeGood    Outcome = "good"
	OutcomePartial Outcome = "partial"
	OutcomeMissed  Outcome = "missed"
)

// Review is a chapter, book or paper the user is asked about from time to time.
type Review struct {
	ID        uuid.UUID `json:"id"`
	BookID    uuid.UUID `json:"book_id"`
	BookTitle string    `json:"book_title"`
	Entry     *EntryRef `json:"entry,omitempty"` // nil for the whole book or paper
	// Due is empty once the schedule is over or was dropped.
	Due   string `json:"due,omitempty"`
	IsDue bool   `json:"is_due,omitzero"`
	Last  *Tally `json:"last,omitempty"` // the latest quiz
	Count int    `json:"quizzes"`
	// Sessions holds every quiz, newest first; only filled when asked for.
	Sessions []ReviewSession `json:"sessions,omitempty"`
}

// Tally sums up one quiz.
type Tally struct {
	On      string  `json:"on"`
	Outcome Outcome `json:"outcome"`
	Good    int     `json:"good"`
	Partial int     `json:"partial"`
	Missed  int     `json:"missed"`
	// Reread names the sections of the answers that were not good.
	Reread []EntryRef `json:"reread,omitempty"`
}

// ReviewSession is one quiz.
type ReviewSession struct {
	On      string         `json:"on"`
	Outcome Outcome        `json:"outcome"`
	Answers []ReviewAnswer `json:"answers"`
}

// ReviewAnswer is one question of a quiz, with what was answered.
type ReviewAnswer struct {
	Question string    `json:"question"`
	Answer   string    `json:"answer"`
	Lang     string    `json:"lang"`
	Outcome  Outcome   `json:"outcome"`
	Feedback string    `json:"feedback"`
	Section  *EntryRef `json:"section,omitempty"`
}

// AnswerInput is a question as it is recorded.
type AnswerInput struct {
	Question string `json:"question" jsonschema:"the question as asked, in English"`
	Answer   string `json:"answer,omitempty" jsonschema:"the user's answer in their own words and language; empty when they did not know"`
	Lang     string `json:"lang,omitempty" jsonschema:"ISO 639-1 language of the answer; default en"`
	Outcome  string `json:"outcome" jsonschema:"good, partial or missed"`
	Feedback string `json:"feedback" jsonschema:"the feedback given, corrections included, in English"`
	Section  string `json:"section,omitempty" jsonschema:"section to reread: entry id, label or exact title"`
}

// ReviewFilter selects reviews.
type ReviewFilter struct {
	Book    uuid.UUID // zero for all
	Due     bool      // only those due today or earlier
	History bool      // fill Sessions
}

func (s *Service) today() string { return s.now().Format(time.DateOnly) }

// reviewTarget resolves the book and chapter of a review.
func (s *Service) reviewTarget(ctx context.Context, book, entry string) (Book, string, error) {
	b, err := s.FindBook(ctx, book)
	if err != nil {
		return b, "", fmt.Errorf("book %q: %w", book, err)
	}
	if strings.TrimSpace(entry) == "" {
		return b, "", nil
	}
	e, ok := resolveEntry(b.TOC, entry)
	if !ok {
		return b, "", fmt.Errorf("no TOC entry %q in %q: %w", entry, b.Title, ErrNotFound)
	}
	return b, e.ID.String(), nil
}

func (s *Service) findReview(ctx context.Context, book uuid.UUID, key string) (db.Review, bool, error) {
	rows, err := s.st.ListReviews(ctx)
	if err != nil {
		return db.Review{}, false, err
	}
	i := slices.IndexFunc(rows, func(r db.Review) bool { return r.BookID.UUID == book && r.EntryKey == key })
	if i < 0 {
		return db.Review{}, false, nil
	}
	return rows[i], true, nil
}

// checkDate accepts a full day; a month is too vague to fall due.
func checkDate(d string) error {
	if _, err := time.Parse(time.DateOnly, d); err != nil {
		return fmt.Errorf("date %q: want YYYY-MM-DD", d)
	}
	return nil
}

// ScheduleReview plans a review of a chapter; due defaults to a week from today.
func (s *Service) ScheduleReview(ctx context.Context, book, entry, due string) (Review, error) {
	b, key, err := s.reviewTarget(ctx, book, entry)
	if err != nil {
		return Review{}, err
	}
	if due == "" {
		due = s.now().AddDate(0, 0, 7).Format(time.DateOnly)
	}
	if err := checkDate(due); err != nil {
		return Review{}, err
	}
	r, ok, err := s.findReview(ctx, b.ID, key)
	if err != nil {
		return Review{}, err
	}
	if ok {
		err = s.st.SetReviewDue(ctx, db.SetReviewDueParams{ID: r.ID, DueOn: ns(due)})
	} else {
		err = s.st.AddReview(ctx, db.AddReviewParams{ID: dbtype.NewV7(), BookID: dbID(b.ID), EntryKey: key, DueOn: ns(due), CreatedAt: s.now()})
	}
	if err != nil {
		return Review{}, err
	}
	return s.review(ctx, b.ID, key)
}

// DropReview stops asking about a chapter; its past quizzes are kept.
func (s *Service) DropReview(ctx context.Context, book, entry string) (Review, error) {
	b, key, err := s.reviewTarget(ctx, book, entry)
	if err != nil {
		return Review{}, err
	}
	r, ok, err := s.findReview(ctx, b.ID, key)
	if err != nil {
		return Review{}, err
	}
	if !ok {
		return Review{}, fmt.Errorf("no review of %q: %w", b.Title, ErrNotFound)
	}
	if err := s.st.SetReviewDue(ctx, db.SetReviewDueParams{ID: r.ID}); err != nil {
		return Review{}, err
	}
	return s.review(ctx, b.ID, key)
}

// overall sums the outcomes of a quiz up.
func overall(as []AnswerInput) Outcome {
	points := 0
	for _, a := range as {
		switch Outcome(a.Outcome) {
		case OutcomeGood:
			points += 2
		case OutcomePartial:
			points++
		}
	}
	switch avg := float64(points) / float64(len(as)); {
	case avg >= 1.5:
		return OutcomeGood
	case avg < 0.75:
		return OutcomeMissed
	}
	return OutcomePartial
}

// nextDue says how many days until the next quiz, or 0 when the schedule is
// over. passed counts the quizzes without a missed question, this one included.
// A missed question brings it back in a week; after that the gaps are about one
// and three months, halved when the answers were only partly right.
func nextDue(passed int, missed bool, outcome Outcome) int {
	if missed {
		return 7
	}
	days := 90
	switch {
	case passed <= 1:
		days = 30
	case passed > 2 && outcome == OutcomeGood:
		return 0
	}
	if outcome != OutcomeGood {
		days /= 2
	}
	return days
}

// RecordReview stores a quiz and plans the next one, scheduling the chapter if
// it was not.
func (s *Service) RecordReview(ctx context.Context, book, entry, date string, answers []AnswerInput) (Review, error) {
	if len(answers) == 0 {
		return Review{}, errors.New("a review needs at least one answer")
	}
	if date == "" {
		date = s.today()
	}
	if err := checkDate(date); err != nil {
		return Review{}, err
	}
	b, key, err := s.reviewTarget(ctx, book, entry)
	if err != nil {
		return Review{}, err
	}
	sessionID := dbtype.NewV7()
	params := make([]db.AddReviewAnswerParams, len(answers))
	missed := false
	for i, a := range answers {
		o := Outcome(strings.ToLower(strings.TrimSpace(a.Outcome)))
		if !slices.Contains([]Outcome{OutcomeGood, OutcomePartial, OutcomeMissed}, o) {
			return Review{}, fmt.Errorf("answer %d: invalid outcome %q (good, partial, missed)", i+1, a.Outcome)
		}
		answers[i].Outcome = string(o)
		missed = missed || o == OutcomeMissed
		question, feedback := strings.TrimSpace(a.Question), strings.TrimSpace(a.Feedback)
		if question == "" || feedback == "" {
			return Review{}, fmt.Errorf("answer %d: needs a question and a feedback", i+1)
		}
		p := db.AddReviewAnswerParams{
			ID: dbtype.NewV7(), SessionID: sessionID, Ordinal: int64(i + 1), Question: question,
			Answer: strings.TrimSpace(a.Answer), Lang: cmp.Or(strings.ToLower(strings.TrimSpace(a.Lang)), "en"),
			Outcome: string(o), Feedback: feedback,
		}
		if strings.TrimSpace(a.Section) != "" {
			e, ok := resolveEntry(b.TOC, a.Section)
			if !ok {
				return Review{}, fmt.Errorf("answer %d: no TOC entry %q in %q: %w", i+1, a.Section, b.Title, ErrNotFound)
			}
			p.SectionKey = e.ID.String()
		}
		params[i] = p
	}

	r, ok, err := s.findReview(ctx, b.ID, key)
	if err != nil {
		return Review{}, err
	}
	passed := 0
	if ok {
		past, err := s.st.ListReviewSessions(ctx, r.ID)
		if err != nil {
			return Review{}, err
		}
		for _, p := range past {
			rows, err := s.st.ListReviewAnswers(ctx, p.ID)
			if err != nil {
				return Review{}, err
			}
			if !slices.ContainsFunc(rows, func(a db.ReviewAnswer) bool { return Outcome(a.Outcome) == OutcomeMissed }) {
				passed++
			}
		}
	}
	if !missed {
		passed++
	}
	outcome := overall(answers)
	var due string
	if days := nextDue(passed, missed, outcome); days > 0 {
		on, _ := time.Parse(time.DateOnly, date)
		due = on.AddDate(0, 0, days).Format(time.DateOnly)
	}

	err = s.st.InTx(ctx, func(tx store.Tx) error {
		id := r.ID
		if !ok {
			id = dbtype.NewV7()
			if err := tx.AddReview(ctx, db.AddReviewParams{ID: id, BookID: dbID(b.ID), EntryKey: key, CreatedAt: s.now()}); err != nil {
				return err
			}
		}
		if err := tx.SetReviewDue(ctx, db.SetReviewDueParams{ID: id, DueOn: ns(due)}); err != nil {
			return err
		}
		if err := tx.AddReviewSession(ctx, db.AddReviewSessionParams{ID: sessionID, ReviewID: id, ReviewedOn: date, Outcome: string(outcome)}); err != nil {
			return err
		}
		for _, p := range params {
			if err := tx.AddReviewAnswer(ctx, p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Review{}, err
	}
	return s.review(ctx, b.ID, key)
}

// review returns one review with its history.
func (s *Service) review(ctx context.Context, book uuid.UUID, key string) (Review, error) {
	all, err := s.Reviews(ctx, ReviewFilter{Book: book, History: true})
	if err != nil {
		return Review{}, err
	}
	i := slices.IndexFunc(all, func(r Review) bool {
		if r.Entry == nil {
			return key == ""
		}
		return r.Entry.ID.String() == key
	})
	if i < 0 {
		return Review{}, fmt.Errorf("review: %w", ErrNotFound)
	}
	return all[i], nil
}

// Reviews lists reviews: the oldest due date first, finished schedules last.
func (s *Service) Reviews(ctx context.Context, filter ReviewFilter) ([]Review, error) {
	rows, err := s.st.ListReviews(ctx)
	if err != nil {
		return nil, err
	}
	today := s.today()
	out := []Review{}
	for _, r := range rows {
		isDue := r.DueOn.Valid && r.DueOn.String <= today
		if (filter.Book != (uuid.UUID{}) && r.BookID.UUID != filter.Book) || (filter.Due && !isDue) {
			continue
		}
		b, err := s.GetBook(ctx, r.BookID.UUID)
		if err != nil {
			return nil, err
		}
		entries := entryIndex(b.TOC)
		ref := func(key string) *EntryRef {
			id, err := uuid.Parse(key)
			if err != nil {
				return nil
			}
			// An entry dropped from the TOC reads as the whole book.
			e, ok := entries[id]
			if !ok {
				return nil
			}
			return &EntryRef{ID: e.ID, Label: e.Label, Title: e.Title, PageStart: e.PageStart}
		}
		v := Review{ID: r.ID.UUID, BookID: b.ID, BookTitle: b.Title, Entry: ref(r.EntryKey), Due: r.DueOn.String, IsDue: isDue}
		sessions, err := s.st.ListReviewSessions(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		slices.Reverse(sessions)
		v.Count = len(sessions)
		for i, q := range sessions {
			if i > 0 && !filter.History {
				break
			}
			answers, err := s.st.ListReviewAnswers(ctx, q.ID)
			if err != nil {
				return nil, err
			}
			session := ReviewSession{On: q.ReviewedOn, Outcome: Outcome(q.Outcome)}
			tally := Tally{On: q.ReviewedOn, Outcome: Outcome(q.Outcome)}
			for _, a := range answers {
				section := ref(a.SectionKey)
				switch Outcome(a.Outcome) {
				case OutcomeGood:
					tally.Good++
				case OutcomePartial:
					tally.Partial++
				default:
					tally.Missed++
				}
				if Outcome(a.Outcome) != OutcomeGood && section != nil &&
					!slices.ContainsFunc(tally.Reread, func(e EntryRef) bool { return e.ID == section.ID }) {
					tally.Reread = append(tally.Reread, *section)
				}
				session.Answers = append(session.Answers, ReviewAnswer{
					Question: a.Question, Answer: a.Answer, Lang: a.Lang,
					Outcome: Outcome(a.Outcome), Feedback: a.Feedback, Section: section,
				})
			}
			if i == 0 {
				v.Last = &tally
			}
			if filter.History {
				v.Sessions = append(v.Sessions, session)
			}
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b Review) int {
		return cmp.Compare(cmp.Or(a.Due, "9999"), cmp.Or(b.Due, "9999"))
	})
	return out, nil
}

// ResolveEntry finds a TOC entry by id, label or exact title.
func ResolveEntry(toc []TOCEntry, ref string) (TOCEntry, bool) { return resolveEntry(toc, ref) }
