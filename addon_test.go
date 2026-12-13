package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

type fakeDevice struct {
	mu      sync.Mutex
	pages   []api.Block
	replies []string
	fired   []map[string]string
	names   []string
	images  int
	closed  int
	cleared int
	patches []api.Block
	sounds  []string
	fireErr error
}

func (f *fakeDevice) PatchScene(_ context.Context, on, id string, with api.Block) error {
	f.patches = append(f.patches, with)
	return nil
}
func (f *fakeDevice) PlaySound(_ context.Context, name string) error {
	f.sounds = append(f.sounds, name)
	return nil
}

func (f *fakeDevice) ReplyCommand(_ context.Context, _ uint64, ok bool, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, text)
	return nil
}
func (f *fakeDevice) Fire(_ context.Context, name string, data map[string]string) error {
	if f.fireErr != nil {
		return f.fireErr
	}
	f.fired = append(f.fired, data)
	f.names = append(f.names, name)
	return nil
}
func (f *fakeDevice) SetScene(_ context.Context, on string, root api.Block) error {
	if err := api.ValidScene(on, root, nil); err != nil {
		return err
	}
	if on == api.OnPage {
		f.pages = append(f.pages, root)
	}
	return nil
}
func (f *fakeDevice) OpenScreen(context.Context) error { return nil }
func (f *fakeDevice) PutImage(context.Context, string, []byte) (api.ImageBudget, error) {
	f.images++
	return api.ImageBudget{}, nil
}
func (f *fakeDevice) HoldAwake(context.Context, time.Duration) (api.Awake, error) {
	return api.Awake{Handle: "h"}, nil
}
func (f *fakeDevice) RenewAwake(context.Context, string, time.Duration) (api.Awake, error) {
	return api.Awake{Handle: "h"}, nil
}
func (f *fakeDevice) ReleaseAwake(context.Context, string) error { return nil }
func (f *fakeDevice) CloseScreen(context.Context) error          { f.closed++; return nil }
func (f *fakeDevice) ClearCard(context.Context) error            { f.cleared++; return nil }

func hasImage(b api.Block) bool {
	if b.Type == api.BlockImage {
		return true
	}
	for _, c := range b.Children {
		if hasImage(c) {
			return true
		}
	}
	return false
}

// The command is answered before the picture has loaded; once it has, the page is drawn with it.
func TestCookAnswersBeforeThePictureLoads(t *testing.T) {
	release := make(chan struct{})
	loads := make(chan string, 1)
	// The download waits until the test lets it end.
	client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		loads <- "started"
		<-release
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("jpeg"))}, nil
	})}
	f := &fakeDevice{}
	a := newAddon(f, slog.New(slog.NewTextHandler(io.Discard, nil)), wordsFor("de"), loader{client: client, sleep: sleepReal})
	ctx := context.Background()
	a.command(ctx, api.CommandEvent{Call: 1, Command: "cook", Args: map[string]any{"title": "Kakao",
		"picture": "https://img.example/k.jpg", "step": float64(1), "steps": float64(2), "text": "Milch erhitzen"}})
	<-loads
	if len(f.replies) != 1 || f.replies[0] != "ok" || hasImage(f.pages[0]) {
		t.Fatalf("replies %v, first page with a picture %v", f.replies, hasImage(f.pages[0]))
	}
	close(release)
	a.picture(ctx, <-a.pictures)
	if f.images != 1 || !hasImage(f.pages[len(f.pages)-1]) {
		t.Errorf("images %d, last page with a picture %v", f.images, hasImage(f.pages[len(f.pages)-1]))
	}
}

// A picture that loads after the recipe changed is not put.
func TestAStalePictureIsDropped(t *testing.T) {
	f := &fakeDevice{}
	a := newAddon(f, slog.New(slog.NewTextHandler(io.Discard, nil)), wordsFor("de"), loader{})
	a.url = "https://img.example/new.jpg"
	a.picture(context.Background(), loaded{url: "https://img.example/old.jpg", b: []byte("jpeg")})
	if f.images != 0 || a.hasPicture {
		t.Errorf("a stale picture was put")
	}
}

func TestTapsGoToHomeAssistant(t *testing.T) {
	f := &fakeDevice{}
	a := newAddon(f, slog.New(slog.NewTextHandler(io.Discard, nil)), wordsFor("de"), loader{})
	ctx := context.Background()
	c := Cooking{Title: "Pfannkuchen", Step: 1, Steps: 3, Text: "Mehl"}
	// Mira answers each tap with the running cooking, which takes taps again.
	for _, ev := range []api.ScreenEvent{
		{Event: api.EventTouch, Touch: api.TouchEvent{ID: idNext}},
		{Event: api.EventChange, Change: api.ChangeEvent{ID: idServings, Value: float64(3)}},
		{Event: api.EventTouch, Touch: api.TouchEvent{ID: idEnd}},
		{Event: api.EventTouch, Touch: api.TouchEvent{ID: "other"}},
	} {
		a.screen(ctx, ev)
		if err := a.cook(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.fired) != 3 || f.fired[0]["action"] != "next" || f.fired[1]["value"] != "3" || f.fired[2]["action"] != "end" {
		t.Errorf("fired %v", f.fired)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// endAddon is an add-on whose wait after the end is a channel the test fires, and the waits asked for.
func endAddon(f *fakeDevice) (*addon, chan time.Time, *[]time.Duration) {
	a := newAddon(f, slog.New(slog.NewTextHandler(io.Discard, nil)), wordsFor("de"), loader{})
	fire := make(chan time.Time, 1)
	var asked []time.Duration
	a.after = func(d time.Duration) <-chan time.Time { asked = append(asked, d); return fire }
	return a, fire, &asked
}

// The last words stay for 10 seconds; then the page is put away and the card taken.
func TestTheEndGoesAway(t *testing.T) {
	f := &fakeDevice{}
	a, fire, asked := endAddon(f)
	ctx := context.Background()
	if err := a.cook(ctx, Cooking{Title: "Pfannkuchen", Step: 1, Steps: 3, Text: "Mehl"}); err != nil {
		t.Fatal(err)
	}
	if err := a.end(ctx, "Kochen beendet"); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 || (*asked)[0] != 10*time.Second || f.closed != 0 || f.cleared != 0 {
		t.Fatalf("after the end: waits %v, closed %d, cleared %d", *asked, f.closed, f.cleared)
	}
	fire <- time.Time{}
	<-a.gone
	a.goAway(ctx)
	if f.closed != 1 || f.cleared != 1 || a.gone != nil {
		t.Errorf("after the wait: closed %d, cleared %d, waiting %v", f.closed, f.cleared, a.gone != nil)
	}
}

// Cooking again within the 10 seconds keeps the page and the card.
func TestCookingAgainKeepsThePage(t *testing.T) {
	f := &fakeDevice{}
	a, _, _ := endAddon(f)
	ctx := context.Background()
	if err := a.end(ctx, "Kochen beendet"); err != nil {
		t.Fatal(err)
	}
	if err := a.cook(ctx, Cooking{Title: "Waffeln", Step: 1, Steps: 2, Text: "Teig"}); err != nil {
		t.Fatal(err)
	}
	if a.gone != nil {
		t.Errorf("the wait after the end still runs after a new cook")
	}
}

// Connected, the add-on tells Home Assistant it is ready.
func TestReadyGoesToHomeAssistant(t *testing.T) {
	f := &fakeDevice{}
	a := newAddon(f, slog.New(slog.NewTextHandler(io.Discard, nil)), wordsFor("de"), loader{})
	a.ready(context.Background())
	if len(f.fired) != 1 || f.names[0] != "ready" || len(f.fired[0]) != 0 {
		t.Errorf("fired %v %v", f.names, f.fired)
	}
}

// A tap is answered at once: the hourglass on the tapped button, the tick, and no further tap until
// Mira draws the page anew (Mira's spec, decision 16).
func TestATapIsAnsweredAtOnce(t *testing.T) {
	f := &fakeDevice{}
	a, _, asked := endAddon(f)
	ctx := context.Background()
	c := Cooking{Title: "Pfannkuchen", Step: 1, Steps: 3, Text: "Mehl"}
	if err := a.cook(ctx, c); err != nil {
		t.Fatal(err)
	}
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idEnd}})
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idEnd}})
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idNext}})
	if len(f.fired) != 1 || len(f.patches) != 1 || f.patches[0].Icon != iconWaiting || f.patches[0].ID != idEnd ||
		len(f.sounds) != 1 || f.sounds[0] != "tick" || len(*asked) != 1 || (*asked)[0] != 30*time.Second {
		t.Fatalf("fired %v, patches %v, sounds %v, waits %v", f.fired, f.patches, f.sounds, *asked)
	}
	// The stepper is held the same way, without an hourglass.
	if err := a.cook(ctx, c); err != nil {
		t.Fatal(err)
	}
	a.screen(ctx, api.ScreenEvent{Event: api.EventChange, Change: api.ChangeEvent{ID: idServings, Value: float64(3)}})
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idNext}})
	if len(f.fired) != 2 || len(f.patches) != 1 || len(f.sounds) != 2 {
		t.Errorf("after the stepper: fired %v, patches %d, sounds %v", f.fired, len(f.patches), f.sounds)
	}
	// cook_end takes taps again too.
	if err := a.end(ctx, "Kochen beendet"); err != nil {
		t.Fatal(err)
	}
	if a.held != nil {
		t.Error("taps still held after the end")
	}
}

// Without an answer from Mira, taps are taken again after 30 seconds and the page is drawn without
// the hourglass; a tap the device does not pass on takes taps again at once.
func TestATapWithoutAnAnswerIsLetGo(t *testing.T) {
	f := &fakeDevice{}
	a, fire, _ := endAddon(f)
	ctx := context.Background()
	if err := a.cook(ctx, Cooking{Title: "Pfannkuchen", Step: 1, Steps: 3, Text: "Mehl"}); err != nil {
		t.Fatal(err)
	}
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idNext}})
	pages := len(f.pages)
	fire <- time.Time{}
	<-a.held
	a.unhold(ctx)
	if a.held != nil || len(f.pages) != pages+1 {
		t.Fatalf("after the safety net: held %v, pages %d", a.held != nil, len(f.pages)-pages)
	}
	if b, _ := find(f.pages[len(f.pages)-1], idNext); b.Icon != "mdi:chevron-right" {
		t.Errorf("next = %q after the safety net", b.Icon)
	}
	f.fireErr = errors.New("unavailable: Home Assistant is not connected")
	a.screen(ctx, api.ScreenEvent{Event: api.EventTouch, Touch: api.TouchEvent{ID: idNext}})
	if a.held != nil {
		t.Error("taps held after a tap that was not passed on")
	}
}
