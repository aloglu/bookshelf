package store

import (
	"fmt"
	"strconv"
	"time"
)

// Bindings a book can have. Mass market counts as paperback.
const (
	Paperback = "paperback"
	Hardcover = "hardcover"
	Cloth     = "cloth"
	Leather   = "leather"
)

// Book is one book on the shelf.
type Book struct {
	ID                 string    `json:"id"`
	Title              string    `json:"title"`
	Author             string    `json:"author"`
	Translator         string    `json:"translator"`
	Publisher          string    `json:"publisher"`
	Published          *int      `json:"published"`
	Pages              *int      `json:"pages"`
	Binding            string    `json:"binding"`
	ISBN               string    `json:"isbn"`  // bare ISBN-13 digits, or ""
	ISSN               string    `json:"issn"`  // a periodical's ISSN, bare eight characters, or ""
	Issue              string    `json:"issue"` // the periodical's issue, as printed ("70–71"), or ""
	Slug               string    `json:"slug"`
	Hidden             bool      `json:"hidden"`
	NotesHidden        bool      `json:"notesHidden"` // visitors can't read this book's notes, public or not
	Cover              string    `json:"cover"`       // file name in the covers folder, or "" for a plain cloth cover
	SpineColor         string    `json:"spineColor"`
	SpineTextColor     string    `json:"spineTextColor"`
	SpineColorOverride string    `json:"spineColorOverride"`
	AddedAt            time.Time `json:"addedAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// Precision says how much of a reading's date is known.
type Precision string

const (
	Instant Precision = "instant" // recorded by Bookshelf at the moment
	Day     Precision = "day"     // a date the owner gave
	Year    Precision = "year"    // only a year
	Unknown Precision = "unknown" // "I don't remember"
)

// When is a point in time known to some precision.
type When struct {
	Time      time.Time `json:"time"`
	Precision Precision `json:"precision"`
}

// Known reports whether there is any date at all.
func (w When) Known() bool { return w.Precision != Unknown && w.Precision != "" }

func (w When) encode() string {
	switch w.Precision {
	case Instant:
		return stamp(w.Time)
	case Day:
		return w.Time.Format("2006-01-02")
	case Year:
		return strconv.Itoa(w.Time.Year())
	default:
		return ""
	}
}

func decodeWhen(value string, p Precision) (When, error) {
	w := When{Precision: p}
	var err error
	switch p {
	case Instant:
		w.Time, err = time.Parse(time.RFC3339Nano, value)
	case Day:
		w.Time, err = time.Parse("2006-01-02", value)
	case Year:
		var y int
		y, err = strconv.Atoi(value)
		w.Time = time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
	case Unknown:
	default:
		err = fmt.Errorf("unknown date precision %q", p)
	}
	return w, err
}

// Outcomes of a reading.
const (
	OutcomeReading  = "reading"
	OutcomeFinished = "finished"
	OutcomeSetAside = "set_aside"
)

// Reading is one time a book was read, tracked or marked as read.
type Reading struct {
	ID       string     `json:"id"`
	BookID   string     `json:"bookId"`
	Started  When       `json:"started"`
	Ended    When       `json:"ended"`
	Outcome  string     `json:"outcome"`
	Progress []Progress `json:"progress"` // oldest first; empty for a reading marked as read
}

// Page is the latest page recorded, or 0.
func (r Reading) Page() int {
	if n := len(r.Progress); n > 0 {
		return r.Progress[n-1].Page
	}
	return 0
}

// Progress is one page update.
type Progress struct {
	Page int       `json:"page"`
	At   time.Time `json:"at"`
}

// Where in a book an entry comes from: a page, a chapter or a location (what
// Kindle gives), always with a number. A location may be a range.
const (
	WherePage    = "page"
	WhereChapter = "chapter"
	WhereLoc     = "loc"
)

// Where is an entry's place in its book.
type Where struct {
	Kind string `json:"kind"`
	N    int    `json:"n"`
	To   int    `json:"to,omitempty"` // the end of a location range
}

// Entry is something the owner kept about a book: a passage as printed, their
// own words, or both, with words possibly on either side of the passage
// (Pre before, Text after). A book has any number; each is public or the
// owner's alone, and can name the reading it came from.
type Entry struct {
	ID        string    `json:"id"`
	BookID    string    `json:"bookId"`
	ReadingID string    `json:"readingId"` // "" for none in particular
	Pre       string    `json:"pre"`       // the owner's words before the passage
	Quote     string    `json:"quote"`     // a passage as printed
	Text      string    `json:"text"`      // the owner's words (after the passage, if there is one)
	Where     *Where    `json:"where"`
	Public    bool      `json:"public"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Passkey is one the owner made for signing in. It works only at the site it
// was made at.
type Passkey struct {
	ID         string // the credential's own id, base64url
	Site       string // the host name it was made at: books.example.com, localhost
	Name       string // what the owner calls it
	Credential []byte // the public key and what goes with it, as JSON (see package auth)
	CreatedAt  time.Time
	UsedAt     time.Time // when it last signed someone in
}

// Session is a signed-in device. It ends with the passkey it signed in with.
type Session struct {
	TokenHash string
	PasskeyID string
	CreatedAt time.Time // when the passkey was checked
	ExpiresAt time.Time
	LastSeen  time.Time
}
