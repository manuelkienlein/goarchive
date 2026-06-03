package progress

import (
	"strings"
	"testing"
)

func TestTrackerReportsInitialAndFinalState(t *testing.T) {
	var events []Event
	tracker := NewTracker(ReporterFunc(func(event Event) {
		events = append(events, event)
	}), PhaseUpload, "part.zip", 10)
	tracker.Add(4)
	tracker.Add(6)
	tracker.Done()

	if len(events) < 2 {
		t.Fatalf("events = %#v, want initial and final snapshots", events)
	}
	initial := events[0]
	final := events[len(events)-1]
	if initial.Current != 0 || initial.Done {
		t.Errorf("initial event = %#v", initial)
	}
	if final.Current != 10 || final.Total != 10 || !final.Done {
		t.Errorf("final event = %#v", final)
	}
}

func TestReaderTracksBytesWithoutOwningCompletion(t *testing.T) {
	var final Event
	tracker := NewTracker(ReporterFunc(func(event Event) { final = event }), PhaseVerify, "archive", 7)
	data := make([]byte, 7)
	read, err := Reader{Source: strings.NewReader("payload"), Tracker: tracker}.Read(data)
	if err != nil || read != 7 {
		t.Fatalf("Read() = %d, %v", read, err)
	}
	tracker.Done()
	if final.Current != 7 || !final.Done {
		t.Errorf("final event = %#v", final)
	}
}

func TestTrackerReportsAndClearsCurrentDetail(t *testing.T) {
	var events []Event
	tracker := NewTracker(ReporterFunc(func(event Event) {
		events = append(events, event)
	}), PhaseConvert, "source files", 5)
	tracker.SetDetailImmediate("photo.bmp")
	tracker.Add(5)
	tracker.Done()

	if len(events) < 3 || events[1].Detail != "photo.bmp" {
		t.Fatalf("events = %#v, want immediate detail", events)
	}
	final := events[len(events)-1]
	if final.Detail != "" || !final.Done || final.Current != 5 {
		t.Errorf("final event = %#v", final)
	}
}
