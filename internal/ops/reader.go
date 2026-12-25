// SPDX-License-Identifier: Unlicense OR MIT

package ops

import (
	"encoding/binary"
)

// Reader parses an ops list.
type Reader struct {
	pc        PC
	stack     []macro
	ops       *Ops
	deferOps  Ops
	deferDone bool

	// Calls makes Decode return macro calls instead of entering them.
	// After a call is returned, Enter descends into it; otherwise
	// decoding continues after the call.
	Calls bool
	call  macroOp

	// limit, when set, ends decoding at the end of one macro.
	limit    *PC
	sawDefer bool
}

// CallKey identifies the operations a macro call runs. It changes when
// the called operations are reset, so it is safe to cache facts about
// them.
type CallKey struct {
	ops        *Ops
	start, end PC
	version    uint32
}

// Ops returns the operations the reader was reset to.
func (r *Reader) Ops() *Ops {
	if len(r.stack) > 0 {
		return r.stack[0].ops
	}
	return r.ops
}

// LastCall returns the key of the call Decode returned last.
func (r *Reader) LastCall() CallKey {
	return CallKey{ops: r.call.ops, start: r.call.start, end: r.call.end, version: r.call.ops.version}
}

// Ops returns the list of operations a call runs.
func (k CallKey) Ops() *Ops { return k.ops }

// Skip continues decoding at pc, which must be in the operations
// being decoded and not inside a macro that has not been entered.
func (r *Reader) Skip(pc PC) { r.pc = pc }

// Enter descends into the call Decode returned last.
func (r *Reader) Enter() {
	r.stack = append(r.stack, macro{ops: r.ops, retPC: r.pc, endPC: r.call.end})
	r.ops = r.call.ops
	r.pc = r.call.start
}

// ResetCall makes the reader decode only the operations of the macro
// identified by k, with nested calls entered.
func (r *Reader) ResetCall(k CallKey) {
	r.ResetAt(k.ops, k.start)
	end := k.end
	r.limit = &end
	// A frame for the macro itself, as when it is called, so that
	// operations that need their enclosing macro find it.
	r.stack = append(r.stack, macro{ops: k.ops, retPC: end, endPC: end})
	r.sawDefer = false
	r.Calls = false
}

// SawDefer reports whether a deferred call was decoded since the last
// reset.
func (r *Reader) SawDefer() bool { return r.sawDefer }

// EncodedOp represents an encoded op returned by
// Reader.
type EncodedOp struct {
	Key  Key
	Data []byte
	Refs []any
}

// Key is a unique key for a given op.
type Key struct {
	ops     *Ops
	pc      uint32
	version uint32
}

// Shadow of op.MacroOp.
type macroOp struct {
	ops   *Ops
	start PC
	end   PC
}

// PC is an instruction counter for an operation list.
type PC struct {
	data uint32
	refs uint32
}

type macro struct {
	ops   *Ops
	retPC PC
	endPC PC
}

type opMacroDef struct {
	endpc PC
}

func (pc PC) Add(op OpType) PC {
	size, numRefs := op.props()
	return PC{
		data: pc.data + size,
		refs: pc.refs + numRefs,
	}
}

// Reset start reading from the beginning of ops.
func (r *Reader) Reset(ops *Ops) {
	r.ResetAt(ops, PC{})
}

// ResetAt is like Reset, except it starts reading from pc.
func (r *Reader) ResetAt(ops *Ops, pc PC) {
	r.stack = r.stack[:0]
	Reset(&r.deferOps)
	r.deferDone = false
	r.pc = pc
	r.ops = ops
	r.limit = nil
	r.sawDefer = false
}

func (r *Reader) Decode() (EncodedOp, bool) {
	if r.ops == nil {
		return EncodedOp{}, false
	}
	deferring := false
	for {
		if len(r.stack) > 0 {
			b := r.stack[len(r.stack)-1]
			if r.pc == b.endPC {
				r.ops = b.ops
				r.pc = b.retPC
				r.stack = r.stack[:len(r.stack)-1]
				continue
			}
		}
		if r.limit != nil && len(r.stack) == 0 && r.pc == *r.limit {
			return EncodedOp{}, false
		}
		data := r.ops.data
		data = data[r.pc.data:]
		refs := r.ops.refs
		if len(data) == 0 {
			if r.deferDone {
				return EncodedOp{}, false
			}
			r.deferDone = true
			// Execute deferred macros.
			r.ops = &r.deferOps
			r.pc = PC{}
			continue
		}
		key := Key{ops: r.ops, pc: r.pc.data, version: r.ops.version}
		t := OpType(data[0])
		n, nrefs := t.props()
		data = data[:n]
		refs = refs[r.pc.refs:]
		refs = refs[:nrefs]
		switch t {
		case TypeDefer:
			r.sawDefer = true
			deferring = true
			r.pc.data += n
			r.pc.refs += nrefs
			continue
		case TypeAux:
			// An Aux operations is always wrapped in a macro, and
			// its length is the remaining space.
			block := r.stack[len(r.stack)-1]
			n += block.endPC.data - r.pc.data - TypeAuxLen
			data = data[:n]
		case TypeCall:
			if deferring {
				deferring = false
				// Copy macro for deferred execution.
				if nrefs != 1 {
					panic("internal error: unexpected number of macro refs")
				}
				deferData := Write1(&r.deferOps, int(n), refs[0])
				copy(deferData, data)
				r.pc.data += n
				r.pc.refs += nrefs
				continue
			}
			var op macroOp
			op.decode(data, refs)
			retPC := r.pc
			retPC.data += n
			retPC.refs += nrefs
			if r.Calls {
				r.call = op
				r.pc = retPC
				return EncodedOp{Key: key, Data: data, Refs: refs}, true
			}
			r.stack = append(r.stack, macro{
				ops:   r.ops,
				retPC: retPC,
				endPC: op.end,
			})
			r.ops = op.ops
			r.pc = op.start
			continue
		case TypeMacro:
			var op opMacroDef
			op.decode(data)
			if op.endpc != (PC{}) {
				r.pc = op.endpc
			} else {
				// Treat an incomplete macro as containing all remaining ops.
				r.pc.data = uint32(len(r.ops.data))
				r.pc.refs = uint32(len(r.ops.refs))
			}
			continue
		}
		r.pc.data += n
		r.pc.refs += nrefs
		return EncodedOp{Key: key, Data: data, Refs: refs}, true
	}
}

func (op *opMacroDef) decode(data []byte) {
	if len(data) < TypeMacroLen || OpType(data[0]) != TypeMacro {
		panic("invalid op")
	}
	bo := binary.LittleEndian
	data = data[:TypeMacroLen]
	op.endpc.data = bo.Uint32(data[1:])
	op.endpc.refs = bo.Uint32(data[5:])
}

func (m *macroOp) decode(data []byte, refs []any) {
	if len(data) < TypeCallLen || len(refs) < 1 || OpType(data[0]) != TypeCall {
		panic("invalid op")
	}
	bo := binary.LittleEndian
	data = data[:TypeCallLen]

	m.ops = refs[0].(*Ops)
	m.start.data = bo.Uint32(data[1:])
	m.start.refs = bo.Uint32(data[5:])
	m.end.data = bo.Uint32(data[9:])
	m.end.refs = bo.Uint32(data[13:])
}
