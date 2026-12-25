// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux && !android && !nox11

package app

import (
	"sort"

	"gioui.org/io/key"
)

// keysymRune returns the character of a keysym, for Latin-1 keysyms,
// Unicode keysyms and the keypad.
func keysymRune(s uint32) rune {
	switch {
	case 0x20 <= s && s <= 0x7e, 0xa0 <= s && s <= 0xff:
		return rune(s)
	case s&0xff000000 == 0x01000000:
		return rune(s & 0x00ffffff)
	case s < 0xfd00:
		i := sort.Search(len(keysymTable), func(i int) bool { return uint32(keysymTable[i][0]) >= s })
		if i < len(keysymTable) && uint32(keysymTable[i][0]) == s {
			return rune(keysymTable[i][1])
		}
	case 0xffb0 <= s && s <= 0xffb9:
		return rune('0' + s - 0xffb0)
	case s == 0xff80:
		return ' '
	case s == 0xffaa:
		return '*'
	case s == 0xffab:
		return '+'
	case s == 0xffad:
		return '-'
	case s == 0xffae:
		return '.'
	case s == 0xffaf:
		return '/'
	}
	return 0
}

func keysymName(s uint32) (key.Name, bool) {
	if 'a' <= s && s <= 'z' {
		return key.Name(rune(s - 'a' + 'A')), true
	}
	if 0xffb0 <= s && s <= 0xffb9 {
		return key.Name(rune(s - 0xffb0 + '0')), true
	}
	if ' ' < s && s <= '~' {
		return key.Name(rune(s)), true
	}
	if 0xffbe <= s && s <= 0xffc9 { // F1 to F12
		return []key.Name{key.NameF1, key.NameF2, key.NameF3, key.NameF4, key.NameF5, key.NameF6,
			key.NameF7, key.NameF8, key.NameF9, key.NameF10, key.NameF11, key.NameF12}[s-0xffbe], true
	}
	names := map[uint32]key.Name{
		0xff1b: key.NameEscape, 0xff51: key.NameLeftArrow, 0xff53: key.NameRightArrow,
		0xff0d: key.NameReturn, 0xff52: key.NameUpArrow, 0xff54: key.NameDownArrow,
		0xff50: key.NameHome, 0xff57: key.NameEnd, 0xff08: key.NameDeleteBackward,
		0xffff: key.NameDeleteForward, 0xff55: key.NamePageUp, 0xff56: key.NamePageDown,
		0xff09: key.NameTab, 0xfe20: key.NameTab, 0x20: key.NameSpace,
		0xffe3: key.NameCtrl, 0xffe4: key.NameCtrl, 0xffe1: key.NameShift, 0xffe2: key.NameShift,
		0xffe9: key.NameAlt, 0xffea: key.NameAlt, 0xffeb: key.NameSuper, 0xffec: key.NameSuper,
		0xff80: key.NameSpace, 0xff89: key.NameTab, 0xff8d: key.NameEnter,
		0xff95: key.NameHome, 0xff96: key.NameLeftArrow, 0xff97: key.NameUpArrow,
		0xff98: key.NameRightArrow, 0xff99: key.NameDownArrow, 0xff9a: key.NamePageUp,
		0xff9b: key.NamePageDown, 0xff9c: key.NameEnd, 0xff9f: key.NameDeleteForward,
	}
	n, ok := names[s]
	return n, ok
}

// deadKeys maps dead keysyms to the combining marks they add.
var deadKeys = map[uint32]rune{
	0xfe50: 0x0300, // grave
	0xfe51: 0x0301, // acute
	0xfe52: 0x0302, // circumflex
	0xfe53: 0x0303, // tilde
	0xfe54: 0x0304, // macron
	0xfe55: 0x0306, // breve
	0xfe56: 0x0307, // dot above
	0xfe57: 0x0308, // diaeresis
	0xfe58: 0x030a, // ring above
	0xfe59: 0x030b, // double acute
	0xfe5a: 0x030c, // caron
	0xfe5b: 0x0327, // cedilla
	0xfe5c: 0x0328, // ogonek
	0xfe60: 0x0323, // dot below
}

// spacingAccent returns the character typed for a dead key alone.
func spacingAccent(mark rune) rune {
	switch mark {
	case 0x0300:
		return '`'
	case 0x0301:
		return '\u00b4'
	case 0x0302:
		return '^'
	case 0x0303:
		return '~'
	case 0x0304:
		return '\u00af'
	case 0x0306:
		return '\u02d8'
	case 0x0307:
		return '\u02d9'
	case 0x0308:
		return '\u00a8'
	case 0x030a:
		return '\u02da'
	case 0x030b:
		return '\u02dd'
	case 0x030c:
		return '\u02c7'
	case 0x0327:
		return '\u00b8'
	case 0x0328:
		return '\u02db'
	}
	return mark
}

// coreModifiers converts the modifier bits of an X key event.
func coreModifiers(state uint32) key.Modifiers {
	var m key.Modifiers
	if state&(1<<0) != 0 {
		m |= key.ModShift
	}
	if state&(1<<2) != 0 {
		m |= key.ModCtrl
	}
	if state&(1<<3) != 0 {
		m |= key.ModAlt
	}
	if state&(1<<6) != 0 {
		m |= key.ModSuper
	}
	return m
}
