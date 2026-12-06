package interactive

import "testing"

func TestHandleManagerKeyNavigation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		start  managerState
		key    KeyPress
		count  int
		max    int
		want   managerState
		action managerAction
	}{
		{"down", managerState{}, KeyPress{Key: KeyDown}, 3, 4, managerState{Cursor: 1}, managerNone},
		{"down at end", managerState{Cursor: 2}, KeyPress{Key: KeyDown}, 3, 4, managerState{Cursor: 2}, managerNone},
		{"down empty", managerState{}, KeyPress{Key: KeyDown}, 0, 4, managerState{}, managerNone},
		{"up", managerState{Cursor: 2}, KeyPress{Key: KeyUp}, 3, 4, managerState{Cursor: 1}, managerNone},
		{"up at top", managerState{}, KeyPress{Key: KeyUp}, 3, 4, managerState{}, managerNone},
		{"page down", managerState{}, KeyPress{Key: KeyPageDown}, 10, 4, managerState{Cursor: 4}, managerNone},
		{"page down clamps", managerState{Cursor: 8}, KeyPress{Key: KeyPageDown}, 10, 4, managerState{Cursor: 9}, managerNone},
		{"page down empty", managerState{}, KeyPress{Key: KeyPageDown}, 0, 4, managerState{}, managerNone},
		{"page up", managerState{Cursor: 5}, KeyPress{Key: KeyPageUp}, 10, 4, managerState{Cursor: 1}, managerNone},
		{"page up clamps", managerState{Cursor: 1}, KeyPress{Key: KeyPageUp}, 10, 4, managerState{}, managerNone},
		{"home", managerState{Cursor: 7}, KeyPress{Key: KeyHome}, 10, 4, managerState{}, managerNone},
		{"end", managerState{}, KeyPress{Key: KeyEnd}, 10, 4, managerState{Cursor: 9}, managerNone},
		{"end empty", managerState{}, KeyPress{Key: KeyEnd}, 0, 4, managerState{}, managerNone},
		{"vim down", managerState{}, KeyPress{Key: KeyRune, Rune: 'j'}, 3, 4, managerState{Cursor: 1}, managerNone},
		{"vim up", managerState{Cursor: 2}, KeyPress{Key: KeyRune, Rune: 'k'}, 3, 4, managerState{Cursor: 1}, managerNone},
		{"vim down at end types", managerState{Cursor: 2}, KeyPress{Key: KeyRune, Rune: 'j'}, 3, 4, managerState{Cursor: 2, Query: "j"}, managerNone},
		{"vim up at top types", managerState{}, KeyPress{Key: KeyRune, Rune: 'k'}, 3, 4, managerState{Query: "k"}, managerNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, action := handleManagerKey(tc.start, tc.key, tc.count, tc.max)
			if got != tc.want || action != tc.action {
				t.Fatalf("got %+v/%v, want %+v/%v", got, action, tc.want, tc.action)
			}
		})
	}
}

func TestHandleManagerKeyActions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		start  managerState
		key    KeyPress
		count  int
		want   managerState
		action managerAction
	}{
		{"ctrl-c exits", managerState{Query: "x"}, KeyPress{Key: KeyCtrlC}, 0, managerState{Query: "x"}, managerExit},
		{"ctrl-d exits", managerState{}, KeyPress{Key: KeyCtrlD}, 0, managerState{}, managerExit},
		{"escape exits when empty", managerState{}, KeyPress{Key: KeyEscape}, 0, managerState{}, managerExit},
		{"escape clears query", managerState{Query: "gh"}, KeyPress{Key: KeyEscape}, 0, managerState{}, managerNone},
		{"enter copies", managerState{Cursor: 1}, KeyPress{Key: KeyEnter}, 2, managerState{Cursor: 1}, managerCopy},
		{"enter on empty does nothing", managerState{}, KeyPress{Key: KeyEnter}, 0, managerState{}, managerNone},
		{"c copies", managerState{}, KeyPress{Key: KeyRune, Rune: 'c'}, 1, managerState{}, managerCopy},
		{"c types when filtering", managerState{Query: "ab"}, KeyPress{Key: KeyRune, Rune: 'c'}, 1, managerState{Query: "abc"}, managerNone},
		{"v views", managerState{}, KeyPress{Key: KeyRune, Rune: 'v'}, 1, managerState{}, managerView},
		{"v types when filtering", managerState{Query: "ab"}, KeyPress{Key: KeyRune, Rune: 'v'}, 1, managerState{Query: "abv"}, managerNone},
		{"a adds", managerState{}, KeyPress{Key: KeyRune, Rune: 'a'}, 0, managerState{}, managerAdd},
		{"a types when filtering", managerState{Query: "x"}, KeyPress{Key: KeyRune, Rune: 'a'}, 0, managerState{Query: "xa"}, managerNone},
		{"d deletes", managerState{}, KeyPress{Key: KeyRune, Rune: 'd'}, 1, managerState{}, managerDelete},
		{"d types when filtering", managerState{Query: "x"}, KeyPress{Key: KeyRune, Rune: 'd'}, 1, managerState{Query: "xd"}, managerNone},
		{"r refreshes", managerState{}, KeyPress{Key: KeyRune, Rune: 'r'}, 0, managerState{}, managerRefresh},
		{"r types when filtering", managerState{Query: "x"}, KeyPress{Key: KeyRune, Rune: 'r'}, 0, managerState{Query: "xr"}, managerNone},
		{"q exits when empty", managerState{}, KeyPress{Key: KeyRune, Rune: 'q'}, 0, managerState{}, managerExit},
		{"q types when filtering", managerState{Query: "x"}, KeyPress{Key: KeyRune, Rune: 'q'}, 0, managerState{Query: "xq"}, managerNone},
		{"typing appends", managerState{}, KeyPress{Key: KeyRune, Rune: '한'}, 0, managerState{Query: "한"}, managerNone},
		{"backspace deletes a byte", managerState{Query: "ab"}, KeyPress{Key: KeyBackspace}, 0, managerState{Query: "a"}, managerNone},
		{"delete deletes rune", managerState{Query: "ab"}, KeyPress{Key: KeyDelete}, 0, managerState{Query: "a"}, managerNone},
		{"backspace empty is safe", managerState{}, KeyPress{Key: KeyBackspace}, 0, managerState{}, managerNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, action := handleManagerKey(tc.start, tc.key, tc.count, 4)
			if got != tc.want || action != tc.action {
				t.Fatalf("got %+v/%v, want %+v/%v", got, action, tc.want, tc.action)
			}
		})
	}
}

func TestHandleManagerKeyStatusLifecycle(t *testing.T) {
	// Any keypress clears the previous notice before applying the new one.
	got, _ := handleManagerKey(managerState{Status: "완료", StatusIsError: true}, KeyPress{Key: KeyDown}, 3, 4)
	if got.Status != "" || got.StatusIsError {
		t.Fatalf("status not reset: %+v", got)
	}
	// Viewing details keeps the notice that was on screen when 'v' was pressed.
	got, action := handleManagerKey(managerState{Status: "완료"}, KeyPress{Key: KeyRune, Rune: 'v'}, 1, 4)
	if action != managerView || got.Status != "완료" || got.StatusIsError {
		t.Fatalf("view lost previous notice: %+v/%v", got, action)
	}
	// Typing replaces the notice with an empty one.
	got, _ = handleManagerKey(managerState{Status: "완료"}, KeyPress{Key: KeyRune, Rune: 'x'}, 1, 4)
	if got.Status != "" || got.Query != "x" {
		t.Fatalf("typing kept notice: %+v", got)
	}
}

func TestHandlePickerKey(t *testing.T) {
	for _, tc := range []struct {
		name   string
		start  pickerState
		key    KeyPress
		count  int
		want   pickerState
		action pickerAction
	}{
		{"down", pickerState{}, KeyPress{Key: KeyDown}, 3, pickerState{Cursor: 1}, pickerNone},
		{"down at end", pickerState{Cursor: 2}, KeyPress{Key: KeyDown}, 3, pickerState{Cursor: 2}, pickerNone},
		{"up", pickerState{Cursor: 1}, KeyPress{Key: KeyUp}, 3, pickerState{}, pickerNone},
		{"up at top", pickerState{}, KeyPress{Key: KeyUp}, 3, pickerState{}, pickerNone},
		{"page down", pickerState{}, KeyPress{Key: KeyPageDown}, 10, pickerState{Cursor: 8}, pickerNone},
		{"page down clamps", pickerState{Cursor: 5}, KeyPress{Key: KeyPageDown}, 10, pickerState{Cursor: 9}, pickerNone},
		{"page up", pickerState{Cursor: 5}, KeyPress{Key: KeyPageUp}, 10, pickerState{}, pickerNone},
		{"home", pickerState{Cursor: 5}, KeyPress{Key: KeyHome}, 10, pickerState{}, pickerNone},
		{"end", pickerState{}, KeyPress{Key: KeyEnd}, 10, pickerState{Cursor: 9}, pickerNone},
		{"vim down", pickerState{}, KeyPress{Key: KeyRune, Rune: 'j'}, 3, pickerState{Cursor: 1}, pickerNone},
		{"vim up", pickerState{Cursor: 2}, KeyPress{Key: KeyRune, Rune: 'k'}, 3, pickerState{Cursor: 1}, pickerNone},
		{"vim down at end types", pickerState{Cursor: 2}, KeyPress{Key: KeyRune, Rune: 'j'}, 3, pickerState{Cursor: 2, Query: "j"}, pickerNone},
		{"typing filters", pickerState{}, KeyPress{Key: KeyRune, Rune: 'g'}, 3, pickerState{Query: "g"}, pickerNone},
		{"backspace", pickerState{Query: "git"}, KeyPress{Key: KeyBackspace}, 3, pickerState{Query: "gi"}, pickerNone},
		{"enter selects", pickerState{Cursor: 1}, KeyPress{Key: KeyEnter}, 3, pickerState{Cursor: 1}, pickerSelect},
		{"enter on empty cancels", pickerState{}, KeyPress{Key: KeyEnter}, 0, pickerState{}, pickerSelect},
		{"escape cancels", pickerState{}, KeyPress{Key: KeyEscape}, 3, pickerState{}, pickerCancel},
		{"ctrl-c cancels", pickerState{}, KeyPress{Key: KeyCtrlC}, 3, pickerState{}, pickerCancel},
		{"ctrl-d cancels", pickerState{}, KeyPress{Key: KeyCtrlD}, 3, pickerState{}, pickerCancel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, action := handlePickerKey(tc.start, tc.key, tc.count, 8)
			if got != tc.want || action != tc.action {
				t.Fatalf("got %+v/%v, want %+v/%v", got, action, tc.want, tc.action)
			}
		})
	}
}

func TestManagerStateCarriesAcrossKeys(t *testing.T) {
	// Successive transitions must compose: each one reads what the previous
	// one returned, which is what the terminal loop must do.
	st := managerState{}
	var action managerAction
	for _, kp := range []KeyPress{
		{Key: KeyDown}, {Key: KeyDown}, {Key: KeyUp},
		{Key: KeyRune, Rune: 'g'}, {Key: KeyRune, Rune: 'h'},
		{Key: KeyBackspace}, {Key: KeyEscape},
	} {
		st, action = handleManagerKey(st, kp, 5, 4)
		if action != managerNone {
			t.Fatalf("unexpected action %v", action)
		}
	}
	if st.Cursor != 1 || st.Query != "" {
		t.Fatalf("state after sequence = %+v", st)
	}
	st, action = handleManagerKey(st, KeyPress{Key: KeyEnter}, 5, 4)
	if action != managerCopy || st.Cursor != 1 {
		t.Fatalf("enter after moves = %+v/%v", st, action)
	}
}

func TestPickerStateCarriesAcrossKeys(t *testing.T) {
	st := pickerState{}
	var action pickerAction
	for _, kp := range []KeyPress{{Key: KeyDown}, {Key: KeyDown}, {Key: KeyUp}} {
		st, action = handlePickerKey(st, kp, 5, 8)
		if action != pickerNone {
			t.Fatalf("action = %v", action)
		}
	}
	st, action = handlePickerKey(st, KeyPress{Key: KeyEnter}, 5, 8)
	if action != pickerSelect || st.Cursor != 1 {
		t.Fatalf("enter after moves = %+v/%v", st, action)
	}
}

func TestManagerStateFilterAfterTyping(t *testing.T) {
	st := managerState{}
	st, _ = handleManagerKey(st, KeyPress{Key: KeyRune, Rune: 'g'}, 2, 4)
	// The query now narrows the list; the next action uses the new count.
	st, action := handleManagerKey(st, KeyPress{Key: KeyEnter}, 1, 4)
	if action != managerCopy || st.Query != "g" {
		t.Fatalf("filtered enter = %+v/%v", st, action)
	}
}
