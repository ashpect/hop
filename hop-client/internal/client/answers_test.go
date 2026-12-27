package client

import (
	"strings"
	"testing"
)

// What Google's servers give back, by its own reference, and what hop writes
// from it. The two results of integrations_cli_test.go are the fuller ones.
func TestAnswers(t *testing.T) {
	slot := func(from, to string) string {
		return `{"start": {"dateTime": "` + from + `"}, "end": {"dateTime": "` + to + `"}}`
	}
	event := func(title, more, from, to string) string {
		return `{"summary": "` + title + `", "description": "add the place", "location": "City Hospital"` + more + `, "start": {` + from + `}, "end": {` + to + `}}`
	}
	at := func(s string) string { return `"dateTime": "` + s + `", "timeZone": "Asia/Kolkata"` }
	file := func(title, mime, day string) string {
		return `{"title": "` + title + `", "mimeType": "` + mime + `", "modifiedTime": "` + day + `", "viewUrl": "https://x"}`
	}
	long := strings.Repeat("long ", 30)
	many := strings.TrimSuffix(strings.Repeat(file(long, "application/pdf", "2027-01-03T09:12:44.000Z")+",", 40), ",")
	cases := []struct{ name, answer, result, want string }{
		{"free, to midnight", "google free times", `{"timeSlots": [` + slot("2027-01-04T00:00:00+05:30", "2027-01-04T10:00:00+05:30") + "," + slot("2027-01-04T18:30:00+05:30", "2027-01-05T00:00:00+05:30") + `]}`,
			"00:00 to 10:00\n18:30 to 24:00\nTimes are in UTC+05:30."},
		{"free all day", "google free times", `{"timeSlots": [` + slot("2027-01-04T00:00:00Z", "2027-01-05T00:00:00Z") + `]}`, "00:00 to 24:00\nTimes are in UTC."},
		{"free, the clocks change", "google free times", `{"timeSlots": [` + slot("2027-03-28T00:00:00+01:00", "2027-03-28T01:00:00+01:00") + "," + slot("2027-03-28T10:00:00+02:00", "2027-03-28T11:00:00+02:00") + `]}`,
			"00:00 to 01:00\n09:00 to 10:00\nTimes are in UTC+01:00."},
		{"free, an hour the zone moves to the next day", "google free times", `{"timeSlots": [` + slot("2027-10-31T00:00:00+02:00", "2027-10-31T01:00:00+02:00") + "," + slot("2027-10-31T23:00:00+01:00", "2027-11-01T00:00:00+01:00") + `]}`,
			"00:00 to 01:00\n1 Nov 00:00 to 1 Nov 01:00\nTimes are in UTC+02:00."},
		{"free, as many as were asked for", "google free times", `{"timeSlots": [` + strings.TrimSuffix(strings.Repeat(slot("2027-01-04T10:00:00Z", "2027-01-04T10:15:00Z")+",", slotsAsked), ",") + `]}`,
			strings.Repeat("10:00 to 10:15\n", slotsAsked) + "and more\nTimes are in UTC."},
		{"never free", "google free times", `{"timeSlots": []}`, "no free time that day"},
		{"never free, the list left out", "google free times", `{}`, "no free time that day"},
		{"another shape", "google free times", `{"slots": []}`, "!"},
		{"a time that is none", "google free times", `{"timeSlots": [{"start": {}, "end": {}}]}`, "!"},
		{"not JSON", "google free times", `Free all day.`, "!"},

		{"events", "google events", `{"timeZone": "Asia/Kolkata", "nextPageToken": "abc", "events": [` + strings.Join([]string{
			event("Offsite", "", `"date": "2027-01-04"`, `"date": "2027-01-06"`),
			event("Atlas\\n review", `, "visibility": "public"`, at("2027-01-04T10:00:00+05:30"), at("2027-01-04T11:30:00+05:30")),
			event("Oncologist", `, "visibility": "private"`, at("2027-01-04T15:00:00+05:30"), at("2027-01-04T16:00:00+05:30")),
			event("Adoption", `, "visibility": "confidential"`, `"date": "2027-01-04"`, `"date": "2027-01-05"`),
			event("Dropped", `, "status": "cancelled"`, at("2027-01-04T17:00:00+05:30"), at("2027-01-04T18:00:00+05:30")),
			event("", "", at("2027-01-04T22:00:00"), at("2027-01-05T00:00:00")),
			event("Night train", "", at("2027-01-04T23:00:00+05:30"), at("2027-01-05T07:00:00+05:30")),
		}, ",") + `]}`, "all day: Offsite\n10:00 to 11:30: Atlas review\n15:00 to 16:00: Private\nall day: Private\n22:00 to 24:00: (no title)\n4 Jan 23:00 to 5 Jan 07:00: Night train\nand more\nTimes are in UTC+05:30."},
		{"no events", "google events", `{"summary": "maya@example.com", "timeZone": "Asia/Kolkata", "accessRole": "owner"}`, "no events that day"},
		{"another shape", "google events", `{"ok": true}`, "!"},

		{"an event that was added", "google added event", event("Added through hop", `, "id": "e1", "htmlLink": "https://www.google.com/calendar/event?eid=zzz"`, at("2027-01-04T10:00:00+05:30"), at("2027-01-04T10:30:00+05:30")),
			"Added: 4 Jan, 10:00 to 10:30.\nTimes are in UTC+05:30."},
		{"an event Google gives in UTC, as it does", "google added event", event("x", "", `"dateTime": "2026-12-31T19:30:00Z", "timeZone": "Asia/Kolkata"`, `"dateTime": "2026-12-31T20:00:00Z", "timeZone": "Asia/Kolkata"`),
			"Added: 1 Jan, 01:00 to 01:30.\nTimes are in UTC+05:30."},
		{"an event at the day's end", "google added event", event("x", "", at("2027-12-31T23:30:00"), at("2028-01-01T00:00:00")), "Added: 31 Dec, 23:30 to 24:00.\nTimes are in UTC+05:30."},
		{"an event with no time", "google added event", `{"id": "e1", "htmlLink": "https://www.google.com/calendar/event?eid=zzz"}`, "Added."},
		{"not an event", "google added event", `Created.`, "Added."},

		{"files, of more", "google recent files", `{"nextPageToken": "abc", "files": [` + file("Atlas plan", "application/vnd.google-apps.document", "2027-01-03T23:12:44.000Z") + "," + file("Budget.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "2027-01-02T00:00:00Z") + "," + file("x.zip", "application/zip", "2027-01-01T00:00:00Z") + `]}`,
			"Atlas plan, document, 2027-01-03\nBudget.xlsx, Excel spreadsheet, 2027-01-02\nx.zip, file, 2027-01-01"},
		{"no files", "google recent files", `{"files": []}`, "no files"},
		{"no files, the list left out", "google recent files", `{}`, "no files"},
		{"another shape", "google recent files", `{"items": []}`, "!"},
		{"a file with no day", "google recent files", `{"files": [{"title": "x", "mimeType": "text/plain"}]}`, "!"},
	}
	for _, c := range cases {
		got, err := answers[c.answer](c.result)
		if err != nil {
			got = "!"
		}
		if got != c.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", c.name, err, got, c.want)
		}
	}
	got, err := answers["google recent files"](`{"files": [` + many + `]}`)
	if err != nil || len(got) > 2000 || !strings.HasSuffix(got, "..., PDF, 2027-01-03\nand more") {
		t.Errorf("40 long names: %d characters, %v\n%s", len(got), err, got)
	}
}
