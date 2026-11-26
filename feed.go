package main

import (
	"regexp"
	"sort"
	"strings"
	"time"
)

// FeedOptions come from the feed URL query, so they can be changed without re-generating the token.
type FeedOptions struct {
	Weeks   int    // horizon: tasks due within this many weeks from today
	Overdue string // "today" (show overdue tasks on today, default) or "hide"
	Name    string // calendar display name
}

type Event struct {
	UID         string
	Summary     string
	Description string
	URL         string
	AllDay      bool
	Start, End  time.Time // AllDay: dates in loc (End exclusive); otherwise instants
	Stamp       time.Time
	Categories  []string
}

var mdLink = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)

// BuildEvents turns unfinished tasks with a due date within the horizon into calendar events.
func BuildEvents(tasks []Task, loc *time.Location, now time.Time, opt FeedOptions, eventMinutes int, taskURL func(uid string) string) []Event {
	nowLocal := now.In(loc)
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	horizon := today.AddDate(0, 0, 7*opt.Weeks) // inclusive last day

	var events []Event
	for _, t := range tasks {
		if t.Status.Finished() || t.DueDate == nil || *t.DueDate == "" || t.UID == "" {
			continue
		}
		dueDay, ok := parseDay(*t.DueDate, loc)
		if !ok || dueDay.After(horizon) {
			continue
		}
		overdue := dueDay.Before(today)
		if overdue && opt.Overdue == "hide" {
			continue
		}

		summary, links := splitLinks(t.Name)
		ev := Event{
			UID:        t.UID + "@tududi-ics",
			Summary:    summary,
			URL:        taskURL(t.UID),
			Stamp:      parseStamp(t.UpdatedAt, now),
			Categories: t.TagNames(),
		}

		var desc []string
		if overdue {
			ev.Summary = "⚠ " + ev.Summary
			desc = append(desc, "Overdue since "+dueDay.Format("2006-01-02"))
		}
		if t.Project != nil && t.Project.Name != "" {
			desc = append(desc, "Project: "+t.Project.Name)
		}
		if len(ev.Categories) > 0 {
			desc = append(desc, "Tags: "+strings.Join(ev.Categories, ", "))
		}
		desc = append(desc, links...)
		if t.Note != nil && strings.TrimSpace(*t.Note) != "" {
			desc = append(desc, "", strings.TrimSpace(*t.Note))
		}
		desc = append(desc, "", "Open in tududi: "+ev.URL)
		ev.Description = strings.TrimSpace(strings.Join(desc, "\n"))

		start, timed := dueInstant(t, dueDay, loc)
		switch {
		case overdue:
			ev.AllDay, ev.Start, ev.End = true, today, today.AddDate(0, 0, 1)
		case timed:
			minutes := eventMinutes
			if t.EstimatedMinutes != nil && *t.EstimatedMinutes > 0 {
				minutes = *t.EstimatedMinutes
			}
			ev.Start, ev.End = start, start.Add(time.Duration(minutes)*time.Minute)
		default:
			ev.AllDay, ev.Start, ev.End = true, dueDay, dueDay.AddDate(0, 0, 1)
		}
		events = append(events, ev)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Start.Before(events[j].Start) })
	return events
}

// parseDay accepts "2006-01-02" and full timestamps (uses the date part as written by tududi).
func parseDay(s string, loc *time.Location) (time.Time, bool) {
	if len(s) < 10 {
		return time.Time{}, false
	}
	d, err := time.ParseInLocation("2006-01-02", s[:10], loc)
	return d, err == nil
}

func dueInstant(t Task, day time.Time, loc *time.Location) (time.Time, bool) {
	if !t.DueHasTime || t.DueTime == nil || *t.DueTime == "" {
		return time.Time{}, false
	}
	hm := *t.DueTime
	if len(hm) > 5 {
		hm = hm[:5] // "15:04:05" → "15:04"
	}
	tm, err := time.Parse("15:04", hm)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), tm.Hour(), tm.Minute(), 0, 0, loc), true
}

func parseStamp(s string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return fallback
}

// splitLinks turns "[text](url)" in task names into plain text, returning the URLs separately.
func splitLinks(name string) (string, []string) {
	var links []string
	plain := mdLink.ReplaceAllStringFunc(name, func(m string) string {
		sub := mdLink.FindStringSubmatch(m)
		links = append(links, sub[2])
		return sub[1]
	})
	plain = strings.TrimSpace(plain)
	if plain == "" {
		plain = "(untitled)"
	}
	return plain, links
}
