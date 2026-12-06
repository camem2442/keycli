package interactive

// managerState is the screen state the manager loop keeps between keypresses.
// It is separate from RunManager so the key transitions can be tested without
// a real terminal.
type managerState struct {
	Query         string
	Cursor        int
	Status        string
	StatusIsError bool
}

type managerAction int

const (
	managerNone managerAction = iota
	managerExit
	managerCopy
	managerView
	managerAdd
	managerDelete
	managerRefresh
)

// handleManagerKey applies one key to the manager state and reports the
// side-effect the loop should run. count is the number of filtered items and
// maxDisplay the visible window size.
func handleManagerKey(st managerState, kp KeyPress, count, maxDisplay int) (managerState, managerAction) {
	prevStatus := st.Status
	st.Status = ""
	st.StatusIsError = false

	switch kp.Key {
	case KeyCtrlC, KeyCtrlD:
		return st, managerExit
	case KeyEscape:
		if st.Query != "" {
			st.Query = ""
			return st, managerNone
		}
		return st, managerExit
	case KeyUp:
		if st.Cursor > 0 {
			st.Cursor--
		}
	case KeyDown:
		if count > 0 && st.Cursor < count-1 {
			st.Cursor++
		}
	case KeyPageUp:
		st.Cursor -= maxDisplay
		if st.Cursor < 0 {
			st.Cursor = 0
		}
	case KeyPageDown:
		st.Cursor += maxDisplay
		if st.Cursor >= count {
			st.Cursor = count - 1
		}
		if st.Cursor < 0 {
			st.Cursor = 0
		}
	case KeyHome:
		st.Cursor = 0
	case KeyEnd:
		if count > 0 {
			st.Cursor = count - 1
		}
	case KeyBackspace, KeyDelete:
		if len(st.Query) > 0 {
			st.Query = st.Query[:len(st.Query)-1]
		}
	case KeyEnter:
		if count > 0 && st.Cursor < count {
			return st, managerCopy
		}
	case KeyRune:
		r := kp.Rune
		switch r {
		case 'q', 'Q':
			if st.Query == "" {
				return st, managerExit
			}
			st.Query += string(r)
		case 'c', 'C':
			if st.Query == "" && count > 0 && st.Cursor < count {
				return st, managerCopy
			}
			st.Query += string(r)
		case 'v', 'V':
			if st.Query == "" && count > 0 && st.Cursor < count {
				// Keep the previous notice visible while the details view runs.
				st.Status = prevStatus
				return st, managerView
			}
			st.Query += string(r)
		case 'a', 'A':
			if st.Query == "" {
				return st, managerAdd
			}
			st.Query += string(r)
		case 'd', 'D':
			if st.Query == "" && count > 0 && st.Cursor < count {
				return st, managerDelete
			}
			st.Query += string(r)
		case 'r', 'R':
			if st.Query == "" {
				return st, managerRefresh
			}
			st.Query += string(r)
		case 'j':
			if st.Query == "" && st.Cursor < count-1 {
				st.Cursor++
			} else {
				st.Query += string(r)
			}
		case 'k':
			if st.Query == "" && st.Cursor > 0 {
				st.Cursor--
			} else {
				st.Query += string(r)
			}
		default:
			st.Query += string(r)
		}
	}
	return st, managerNone
}

// pickerState is the selection prompt state.
type pickerState struct {
	Query  string
	Cursor int
}

type pickerAction int

const (
	pickerNone pickerAction = iota
	pickerCancel
	pickerSelect
)

// handlePickerKey applies one key to the selection prompt state.
func handlePickerKey(st pickerState, kp KeyPress, count, maxDisplay int) (pickerState, pickerAction) {
	switch kp.Key {
	case KeyCtrlC, KeyCtrlD, KeyEscape:
		return st, pickerCancel
	case KeyEnter:
		return st, pickerSelect
	case KeyUp:
		if st.Cursor > 0 {
			st.Cursor--
		}
	case KeyDown:
		if count > 0 && st.Cursor < count-1 {
			st.Cursor++
		}
	case KeyPageUp:
		st.Cursor -= maxDisplay
		if st.Cursor < 0 {
			st.Cursor = 0
		}
	case KeyPageDown:
		st.Cursor += maxDisplay
		if st.Cursor >= count {
			st.Cursor = count - 1
		}
		if st.Cursor < 0 {
			st.Cursor = 0
		}
	case KeyHome:
		st.Cursor = 0
	case KeyEnd:
		if count > 0 {
			st.Cursor = count - 1
		}
	case KeyBackspace, KeyDelete:
		if len(st.Query) > 0 {
			st.Query = st.Query[:len(st.Query)-1]
		}
	case KeyRune:
		if st.Query == "" && kp.Rune == 'k' && st.Cursor > 0 {
			st.Cursor--
			return st, pickerNone
		}
		if st.Query == "" && kp.Rune == 'j' && st.Cursor < count-1 {
			st.Cursor++
			return st, pickerNone
		}
		st.Query += string(kp.Rune)
	}
	return st, pickerNone
}
