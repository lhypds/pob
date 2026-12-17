package bridge

import "testing"

// A drag a person made is replayed with their hold and stay, to the nearest
// 10ms, never held for less than a plain drag is, and written down bare when
// that comes to a plain drag's.
func TestRecordedDragTiming(t *testing.T) {
	cases := []struct {
		hold, stay int
		want       DragTiming
		args       string
	}{
		{40, 0, DragTiming{Hold: 200, Stay: 0}, ""},
		{40, 3, DragTiming{Hold: 200, Stay: 0}, ""},
		{40, 137, DragTiming{Hold: 200, Stay: 140}, ", 200ms, 140ms"},
		{613, 0, DragTiming{Hold: 610, Stay: 0}, ", 610ms, 0ms"},
		{-50, -50, DragTiming{Hold: 200, Stay: 0}, ""},
		{99999, 99999, DragTiming{Hold: MaxDragWait, Stay: MaxDragWait}, ", 10000ms, 10000ms"},
	}
	for _, c := range cases {
		got := RecordedDragTiming(c.hold, c.stay)
		if got != c.want || got.MacroArgs() != c.args {
			t.Errorf("RecordedDragTiming(%d, %d) = %+v %q, want %+v %q", c.hold, c.stay, got, got.MacroArgs(), c.want, c.args)
		}
	}
}
