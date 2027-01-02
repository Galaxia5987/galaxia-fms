package dsctl

import (
	"github.com/stretchr/testify/assert"
	"golang.org/x/sys/windows"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

type testMessage struct {
	Window  uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
}

// openTestWindow opens an ordinary window with a title bar on a thread of its own, as an app's window has.
func openTestWindow(t *testing.T, title string) *Window {
	opened := make(chan uintptr)
	go func() {
		runtime.LockOSThread()
		class, _ := windows.UTF16PtrFromString("Static")
		text, _ := windows.UTF16PtrFromString(title)
		const overlappedVisible = 0x10CF0000
		handle, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)),
			uintptr(unsafe.Pointer(text)), overlappedVisible, 50, 50, 600, 300, 0, 0, 0, 0)
		opened <- handle
		var message testMessage
		for {
			if got, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0); int32(got) <= 0 {
				return
			}
			_, _, _ = user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
		}
	}()
	handle := <-opened
	if handle == 0 {
		t.Skip("this session opens no windows")
	}
	return &Window{handle: handle}
}

func primaryMonitor(t *testing.T) Monitor {
	monitors, err := Monitors()
	assert.Nil(t, err)
	for _, monitor := range monitors {
		if monitor.Primary {
			return monitor
		}
	}
	t.Skip("this session has no screen")
	return Monitor{}
}

// workSoon waits for the work area to be so: Windows' shell changes it a moment after a bar comes or goes.
func workSoon(t *testing.T, is func(work Rect) bool) bool {
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if is(primaryMonitor(t).Work) {
			return true
		}
	}
	return false
}

// The strip takes its line out of the work area, so that a maximized editor ends below it, and gives it back.
func TestDockReservesALineAndGivesItBack(t *testing.T) {
	before := primaryMonitor(t)
	window := openTestWindow(t, "Galaxia strip test")
	edge := Rect{X: before.Work.X, Y: before.Work.Y, Width: before.Work.Width, Height: 40}
	window.Frameless()
	release, err := window.Dock(edge, EdgeTop)
	defer release()
	assert.Equal(t, edge, window.Rect(), "with no title bar or border, and in its place")
	if err != nil {
		t.Skipf("this session has no shell that keeps lines free: %v", err)
	}
	workY := func(want int) bool { return workSoon(t, func(work Rect) bool { return work.Y == want }) }
	if !workY(edge.Bottom()) {
		t.Skip("the shell of this session takes the strip but keeps no line free, as Wine's does")
	}
	assert.Equal(t, before.Work, primaryMonitor(t).WithStrip(edge).Work)
	release()
	release()
	assert.True(t, workY(before.Work.Y), "the line is given back")
	t.Log("A line was kept free and given back")
}

// The stops take a column at the right edge beside the strip, over every other window.
func TestDockTheStopsUnderAStrip(t *testing.T) {
	before := primaryMonitor(t)
	layout := ComputeLayout(before, LayoutOptions{Kind: KindProgramming})
	strip, stops := openTestWindow(t, "Galaxia strip test 2"), openTestWindow(t, "Galaxia stops test")
	strip.Frameless()
	stops.Frameless()
	releaseStrip, err := strip.Dock(layout.Strip, EdgeTop)
	defer releaseStrip()
	if err != nil {
		t.Skipf("this session has no shell that keeps places free: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	releaseStops, err := stops.Dock(layout.Panel, EdgeRight)
	defer releaseStops()
	stops.Topmost()
	assert.Nil(t, err)
	assert.Equal(t, layout.Panel, stops.Rect())
	style, _, _ := user32.NewProc("GetWindowLongW").Call(stops.handle, ^uintptr(19)) // GWL_EXSTYLE
	assert.NotZero(t, style&8, "WS_EX_TOPMOST")
	if !workSoon(t, func(work Rect) bool { return work.Right() == layout.Panel.X && work.Y == layout.Strip.Bottom() }) {
		if primaryMonitor(t).Work != before.Work {
			t.Fatalf("only a part is kept free: %v", primaryMonitor(t).Work)
		}
		t.Skip("the shell of this session keeps no place free, as Wine's does")
	}
	assert.Equal(t, before, primaryMonitor(t).WithStrip(layout.Strip).WithStops(layout.Panel))
	start := time.Now()
	releaseStops()
	if !workSoon(t, func(work Rect) bool { return work.Right() == before.Work.Right() }) {
		t.Errorf("the stops' column was not given back: %v", primaryMonitor(t).Work)
	}
	t.Logf("The column came back after %v", time.Since(start))
	releaseStrip()
	assert.True(t, workSoon(t, func(work Rect) bool { return work == before.Work }), "%v", primaryMonitor(t).Work)
}

// Windows can put the strip back where it was while its line is taken out of the work area.
func TestDockHoldsItsPlace(t *testing.T) {
	before := primaryMonitor(t)
	window := openTestWindow(t, "Galaxia strip test 3")
	window.Frameless()
	old := window.Rect()
	edge := Rect{X: before.Work.X, Y: before.Work.Y, Width: before.Work.Width, Height: 40}
	putBack := make(chan bool, 1)
	go func() {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			if window.Rect() == edge {
				time.Sleep(50 * time.Millisecond)
				window.Place(old)
				putBack <- true
				return
			}
		}
		putBack <- false
	}()
	release, err := window.Dock(edge, EdgeTop)
	defer release()
	assert.True(t, <-putBack)
	if err != nil {
		t.Skipf("this session has no shell that keeps lines free: %v", err)
	}
	assert.Equal(t, edge, window.Rect())
	release()
	assert.True(t, workSoon(t, func(work Rect) bool { return work == before.Work }))
}

// A window that is closed while it is put in its place is not waited for.
func TestDockEndsWithItsWindow(t *testing.T) {
	before := primaryMonitor(t)
	window := openTestWindow(t, "Galaxia strip test 4")
	window.Frameless()
	edge := Rect{X: before.Work.X, Y: before.Work.Y, Width: before.Work.Width, Height: 40}
	closed := make(chan time.Time, 1)
	go func() {
		for end := time.Now().Add(5 * time.Second); window.Rect() != edge && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		_, _, _ = user32.NewProc("SendMessageW").Call(window.handle, 0x0010, 0, 0) // WM_CLOSE
		closed <- time.Now()
	}()
	release, err := window.Dock(edge, EdgeTop)
	ended := time.Now()
	release()
	if err == errNoReservation || err == errReservationElsewhere {
		t.Skipf("this session has no shell that keeps lines free: %v", err)
	}
	assert.Equal(t, errMovedAway, err)
	assert.Less(t, ended.Sub(<-closed), 200*time.Millisecond)
	assert.True(t, workSoon(t, func(work Rect) bool { return work == before.Work }))
}

// A window that cannot be as small as its place rests where Windows lets it, and is not moved again and again.
func TestDockTakesAWindowThatDoesNotFit(t *testing.T) {
	before := primaryMonitor(t)
	window := openTestWindow(t, "Galaxia strip test 5") // With its title bar, Windows keeps it higher than this.
	old := window.Rect()
	edge := Rect{X: before.Work.X, Y: before.Work.Y, Width: before.Work.Width, Height: 10}
	nudged := make(chan Rect, 1)
	go func() {
		for end := time.Now().Add(5 * time.Second); window.Rect() == old && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		rests := window.Rect()
		// A few pixels on, so that a second move would show.
		_, _, _ = procSetWindowPos.Call(window.handle, 0, 20, 20, 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
		nudged <- rests
	}()
	release, err := window.Dock(edge, EdgeTop)
	defer release()
	rests := <-nudged
	if err == errNoReservation || err == errReservationElsewhere {
		t.Skipf("this session has no shell that keeps lines free: %v", err)
	}
	assert.Nil(t, err)
	assert.NotEqual(t, old, rests)
	assert.Greater(t, rests.Height, edge.Height, "the window was to be too large for its place")
	assert.Equal(t, rests.Y+20-edge.Y, window.Rect().Y, "moved once and then left alone")
	release()
	assert.True(t, workSoon(t, func(work Rect) bool { return work == before.Work }))

	// Nor is it an error when it rested there before.
	window.Place(edge)
	assert.Equal(t, rests, window.Rect())
	again, err := window.Dock(edge, EdgeTop)
	defer again()
	assert.Nil(t, err)
	assert.Equal(t, rests, window.Rect())
	again()
	assert.True(t, workSoon(t, func(work Rect) bool { return work == before.Work }))
}
