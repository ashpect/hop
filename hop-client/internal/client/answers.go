package client

// The answers of hop's own integrations are written by hop's code from what
// the tool gave back, never by the model of the run: Google's events and
// files carry more than an action gives (places, people, links, the titles of
// private events), and words others wrote, which could tell a model to pass
// that on. A result hop cannot read fails the run.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
)

// answers are the ways hop writes an answer, by the name a live action keeps.
var answers = map[string]func(result string) (string, error){
	"google free times":   freeTimes,
	"google events":       eventTitles,
	"google added event":  addedEvent,
	"google recent files": fileNames,
}

const andMore = "and more"

// googleTime is Google Calendar's DateOrDateTime.
type googleTime struct {
	Date     string `json:"date"`
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

// at is the moment, in the zone Google wrote it in.
func (g googleTime) at() (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, g.DateTime); err == nil {
		return t, nil
	}
	zone, err := time.LoadLocation(g.TimeZone)
	if err != nil || g.TimeZone == "" {
		return time.Time{}, errors.New("a time with no zone")
	}
	return time.ParseInLocation("2006-01-02T15:04:05", g.DateTime, zone)
}

// span is a start and an end in zone, with the day too when they are of two
// days, or when zone moves the start to another day than its own. Midnight at
// the end of a day is 24:00.
func span(from, to googleTime, zone *time.Location) (string, error) {
	a, err := from.at()
	b, err2 := to.at()
	if err = errors.Join(err, err2); err != nil {
		return "", err
	}
	own := a.Format(time.DateOnly)
	a, b = a.In(zone), b.In(zone)
	last := b.Add(-time.Nanosecond) // an end is the first moment that is not in it
	if day := a.Format(time.DateOnly); (day != last.Format(time.DateOnly) || day != own) && a.Before(b) {
		return a.Format("2 Jan 15:04") + " to " + b.Format("2 Jan 15:04"), nil
	}
	end := b.Format("15:04")
	if end == "00:00" && a.Before(b) {
		end = "24:00"
	}
	return a.Format("15:04") + " to " + end, nil
}

func zoneWords(zone *time.Location) string {
	return "Times are in UTC" + strings.TrimSuffix(time.Unix(0, 0).In(zone).Format("Z07:00"), "Z") + "."
}

// fixed is the zone of a moment as a fixed offset, so one answer has one zone
// on the day the clocks change too.
func fixed(t time.Time) *time.Location {
	_, offset := t.Zone()
	return time.FixedZone("", offset)
}

// one is a title or a name as one line of at most 60 characters.
func one(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:57])) + "..."
	}
	return s
}

// written joins the lines of an answer, and says so when there are more than
// it holds: a field is at most 2000 characters.
func written(lines []string, more bool, none, foot string) string {
	if len(lines) == 0 && !more {
		return none
	}
	room := 1900 - len([]rune(foot))
	for i, l := range lines {
		if room -= len([]rune(l)) + 1; room < 0 {
			lines, more = lines[:i], true
			break
		}
	}
	if more {
		lines = append(lines, andMore)
	}
	if foot != "" {
		lines = append(lines, foot)
	}
	return strings.Join(lines, "\n")
}

// freeTimes writes the answer of suggest_time.
func freeTimes(result string) (string, error) {
	var r struct {
		Slots *[]struct{ Start, End googleTime } `json:"timeSlots"`
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		return "", err
	}
	if r.Slots == nil { // no times and no list: Google leaves an empty list out
		var any map[string]json.RawMessage
		if json.Unmarshal([]byte(result), &any) != nil || len(any) != 0 {
			return "", errors.New("no timeSlots")
		}
		return "no free time that day", nil
	}
	var lines []string
	var zone *time.Location
	for _, s := range *r.Slots {
		if zone == nil {
			t, err := s.Start.at()
			if err != nil {
				return "", err
			}
			zone = fixed(t)
		}
		l, err := span(s.Start, s.End, zone)
		if err != nil {
			return "", err
		}
		lines = append(lines, l)
	}
	if zone == nil {
		return "no free time that day", nil
	}
	return written(lines, len(lines) >= slotsAsked, "", zoneWords(zone)), nil
}

// eventTitles writes the answer of list_events: a time and a title, and
// Private for the title of an event that is not for everyone who sees the calendar.
func eventTitles(result string) (string, error) {
	var r struct {
		TimeZone string `json:"timeZone"`
		Role     string `json:"accessRole"`
		Next     string `json:"nextPageToken"`
		Events   []struct {
			Status, Summary, Visibility string
			Start, End                  googleTime
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		return "", err
	}
	if r.Events == nil && r.TimeZone == "" && r.Role == "" { // not a calendar's answer
		return "", errors.New("no events")
	}
	var lines []string
	var zone *time.Location
	for _, e := range r.Events {
		if e.Status == "cancelled" {
			continue
		}
		title := one(e.Summary)
		switch e.Visibility {
		case "", "default", "public":
			if title == "" {
				title = "(no title)"
			}
		default:
			title = "Private"
		}
		if e.Start.DateTime == "" && e.Start.Date != "" {
			lines = append(lines, "all day: "+title)
			continue
		}
		if zone == nil {
			t, err := e.Start.at()
			if err != nil {
				return "", err
			}
			zone = fixed(t)
		}
		when, err := span(e.Start, e.End, zone)
		if err != nil {
			return "", err
		}
		lines = append(lines, when+": "+title)
	}
	foot := ""
	if zone != nil {
		foot = zoneWords(zone)
	}
	return written(lines, r.Next != "", "no events that day", foot), nil
}

// addedEvent writes the answer of create_event, from the event that came
// back: its day and its times, never its link or id. The event is made by
// then: a result hop cannot read must not say it failed, or it is made twice.
func addedEvent(result string) (string, error) {
	var e struct{ Start, End googleTime }
	json.Unmarshal([]byte(result), &e)
	from, err := e.Start.at()
	if err != nil {
		return "Added.", nil
	}
	// Google gives a new event's times in UTC, and names the calendar's zone beside them.
	if named, err := time.LoadLocation(e.Start.TimeZone); err == nil && e.Start.TimeZone != "" {
		from = from.In(named)
	}
	zone := fixed(from)
	e.Start.DateTime = from.Format(time.RFC3339) // its own day is the calendar's too
	when, err := span(e.Start, e.End, zone)
	if err != nil {
		return "Added.", nil
	}
	return "Added: " + from.Format("2 Jan") + ", " + when + ".\n" + zoneWords(zone), nil
}

// kinds are the words for a file's type.
var kinds = []struct{ prefix, words string }{
	{"application/vnd.google-apps.document", "document"}, {"application/vnd.google-apps.spreadsheet", "spreadsheet"},
	{"application/vnd.google-apps.presentation", "presentation"}, {"application/vnd.google-apps.form", "form"},
	{"application/pdf", "PDF"}, {"image/", "image"}, {"video/", "video"}, {"audio/", "audio"}, {"text/", "text"},
	{"application/vnd.openxmlformats-officedocument.wordprocessingml", "Word document"},
	{"application/vnd.openxmlformats-officedocument.spreadsheetml", "Excel spreadsheet"},
	{"application/vnd.openxmlformats-officedocument.presentationml", "PowerPoint presentation"},
}

func kindWords(mime string) string {
	for _, k := range kinds {
		if strings.HasPrefix(mime, k.prefix) {
			return k.words
		}
	}
	return "file"
}

// fileNames writes the answer of search_files: a name, a kind and a day.
// Nobody is promised all of them, so a next page is not said.
func fileNames(result string) (string, error) {
	var r struct {
		Files []struct {
			Title    string `json:"title"`
			MimeType string `json:"mimeType"`
			Modified string `json:"modifiedTime"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(result), &r); err != nil {
		return "", err
	}
	if r.Files == nil {
		var any map[string]json.RawMessage
		if json.Unmarshal([]byte(result), &any) != nil || len(any) != 0 {
			return "", errors.New("no files")
		}
	}
	var lines []string
	for _, f := range r.Files {
		t, err := time.Parse(time.RFC3339, f.Modified)
		if err != nil || f.MimeType == "" {
			return "", errors.New("a file with no day or no kind")
		}
		lines = append(lines, one(f.Title)+", "+kindWords(f.MimeType)+", "+t.UTC().Format(time.DateOnly))
	}
	return written(lines, false, "no files", ""), nil
}
