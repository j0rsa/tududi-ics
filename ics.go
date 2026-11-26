package main

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// WriteICS renders events as an RFC 5545 VCALENDAR. Timed events are written in UTC, so no VTIMEZONE is needed.
func WriteICS(w io.Writer, calName string, events []Event, refresh time.Duration) error {
	bw := bufio.NewWriter(w)
	line := func(s string) { writeFolded(bw, s) }

	ttl := "PT" + strconv.Itoa(max(1, int(refresh.Minutes()))) + "M"
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//tududi-ics//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escapeText(calName))
	line("NAME:" + escapeText(calName))
	line("X-PUBLISHED-TTL:" + ttl)
	line("REFRESH-INTERVAL;VALUE=DURATION:" + ttl)
	for _, e := range events {
		line("BEGIN:VEVENT")
		line("UID:" + e.UID)
		line("DTSTAMP:" + utc(e.Stamp))
		if e.AllDay {
			line("DTSTART;VALUE=DATE:" + e.Start.Format("20060102"))
			line("DTEND;VALUE=DATE:" + e.End.Format("20060102"))
		} else {
			line("DTSTART:" + utc(e.Start))
			line("DTEND:" + utc(e.End))
		}
		line("SUMMARY:" + escapeText(e.Summary))
		if e.Description != "" {
			line("DESCRIPTION:" + escapeText(e.Description))
		}
		if e.URL != "" {
			line("URL:" + e.URL)
		}
		if len(e.Categories) > 0 {
			cats := make([]string, len(e.Categories))
			for i, c := range e.Categories {
				cats[i] = escapeText(c)
			}
			line("CATEGORIES:" + strings.Join(cats, ","))
		}
		line("TRANSP:TRANSPARENT") // tasks should not mark the user as busy
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return bw.Flush()
}

func utc(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

func escapeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(s)
}

// writeFolded writes one content line, folded at 75 octets without splitting UTF-8 sequences.
func writeFolded(w *bufio.Writer, s string) {
	limit := 75
	for len(s) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		w.WriteString(s[:cut])
		w.WriteString("\r\n ")
		s = s[cut:]
		limit = 74 // continuation lines start with a space
	}
	w.WriteString(s)
	w.WriteString("\r\n")
}
