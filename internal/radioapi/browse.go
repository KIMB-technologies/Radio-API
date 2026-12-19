package radioapi

import (
	"strconv"
	"sync"
)

// The Radio-Browser pages are the views of the service (see service.Browse). The adapter keeps only what the
// legacy app keeps for them: the last Radio-Browser page of each radio, which is the previous page of a
// station that was played from the search.

// browseLink returns the URL of a Radio-Browser page (legacy browseUrl).
func browseLink(t Text, by, term string, offset int) string {
	link := "radio-browser?by=" + rawURLEncode(by) + "&term=" + rawURLEncode(term)
	if offset > 0 {
		link += "&offset=" + strconv.Itoa(offset)
	}
	return t.URL(link)
}

// lastBrowses holds the last Radio-Browser URL per radio ID. It is not persisted.
type lastBrowses struct {
	mu   sync.Mutex
	byID map[int]string
}

// set remembers the last Radio-Browser page of a radio.
func (l *lastBrowses) set(radioID int, link string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byID == nil {
		l.byID = map[int]string{}
	}
	l.byID[radioID] = link
}

// get returns the last Radio-Browser page of a radio.
func (l *lastBrowses) get(radioID int) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	link, ok := l.byID[radioID]
	return link, ok
}

// offsetOf reads a Radio-Browser offset. A value that is not a number gives 0.
func offsetOf(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
