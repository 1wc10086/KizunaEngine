package script

import (
	"fmt"
	"os"
)

// CallBack is the host surface the VM drives. Only the methods the original
// class declares pure virtual are required; everything else has a default via
// the optional interfaces below (or by embedding CallBackBase).
//
// Slices and strings are borrowed for the duration of one callback. Hosts that
// retain them must copy.
type CallBack interface {
	ReceiveScriptCommand(command Word, para1 Value, text string, para3 Value)
	PreReceiveScriptData(command Word, para1 Value, text string)
	ReceiveUserCommand0(command Word, parameters []Value)
	ReceiveUserFunction0(command Word, parameters []Value)
	GetVarData(index Word) Value
	GetCalcuVarData(index Word) Value
	SetVarData(index Word, value Value)
}

// UserEventReceiver overrides the default USER COMMAND/FUNCTION dispatch.
type UserEventReceiver interface {
	// ReceiveUserEvent returns false to request the unhandled fallback.
	ReceiveUserEvent(identify Word, id Word, parameters []Value) bool
}

// CalcuVarSetter overrides where calculated variables (index < 100) go.
type CalcuVarSetter interface {
	SetCalcuVarData(index Word, value Value)
}

// OptionalScriptDataReceiver receives SCRIPT data that may have no name. The
// reference uses a null pointer to mean the script supplied -1; hasName keeps
// that distinct from an empty filename.
type OptionalScriptDataReceiver interface {
	PreReceiveOptionalScriptData(command Word, kind Value, name string, hasName bool)
}

// UnhandledInstructionReceiver overrides the default stderr log line.
type UnhandledInstructionReceiver interface {
	UnhandledInstruction(pc WordIndex, identify Word, opcode Word)
}

// SystemEventReceiver overrides the default SystemEvent adaptation.
type SystemEventReceiver interface {
	// ReceiveSystemEvent returns false to request the unhandled fallback.
	ReceiveSystemEvent(event *SystemEvent) bool
}

// NumericScriptCommandReceiver is the original scalar callback used for
// numeric and selection payloads.
type NumericScriptCommandReceiver interface {
	ReceiveNumericScriptCommand(op Word, primary Value, parameters []Value, trailing Value) bool
}

// SkipFlagHolder shares F4/F5 skip state. All VMs of one scheduler share the
// same host, so the flags are shared too. Embed CallBackBase to get this.
type SkipFlagHolder interface {
	GetSkipFlags() SkipFlags
	SetSkipFlags(flags SkipFlags)
}

// CallBackBase is meant to be embedded in a host callback. It supplies the
// skip-flag state and the default unhandled-instruction log. It deliberately
// does not implement the adaptable callbacks: Go embedding has no virtual
// dispatch, so the VM itself performs the default adaptation against the
// outer host.
type CallBackBase struct {
	skipFlags SkipFlags
}

func (b *CallBackBase) GetSkipFlags() SkipFlags      { return b.skipFlags }
func (b *CallBackBase) SetSkipFlags(flags SkipFlags) { b.skipFlags = flags }
func (b *CallBackBase) ClearSkipFlags()              { b.skipFlags = SkipFlags{} }
func (b *CallBackBase) UnhandledInstruction(pc WordIndex, identify Word, opcode Word) {
	fmt.Fprintf(os.Stderr, "SystemNNN: skipped unhandled instruction %08x/%08x at word %d\n", identify, opcode, pc)
}

func receiveSystemEvent(host CallBack, event *SystemEvent) bool {
	if receiver, ok := host.(SystemEventReceiver); ok {
		return receiver.ReceiveSystemEvent(event)
	}
	// Default adaptation from the reference CScriptCallBack::ReceiveSystemEvent.
	if event.Payload == SystemPayloadNumeric || event.Payload == SystemPayloadSelection {
		if numeric, ok := host.(NumericScriptCommandReceiver); ok {
			return numeric.ReceiveNumericScriptCommand(event.Opcode, event.Primary, event.Parameters, event.Trailing)
		}
		return false
	}
	host.ReceiveScriptCommand(event.Opcode, event.Primary, event.Text, event.Trailing)
	return true
}

func receiveUserEvent(host CallBack, identify Word, id Word, parameters []Value) bool {
	if receiver, ok := host.(UserEventReceiver); ok {
		return receiver.ReceiveUserEvent(identify, id, parameters)
	}
	if identify == identifyCommand {
		host.ReceiveUserCommand0(id, parameters)
	} else {
		host.ReceiveUserFunction0(id, parameters)
	}
	return true
}

func unhandledInstruction(host CallBack, pc WordIndex, identify Word, opcode Word) {
	if receiver, ok := host.(UnhandledInstructionReceiver); ok {
		receiver.UnhandledInstruction(pc, identify, opcode)
		return
	}
	fmt.Fprintf(os.Stderr, "SystemNNN: skipped unhandled instruction %08x/%08x at word %d\n", identify, opcode, pc)
}

func setCalcuVarData(host CallBack, index Word, value Value) {
	if setter, ok := host.(CalcuVarSetter); ok {
		setter.SetCalcuVarData(index, value)
		return
	}
	host.SetVarData(index, value)
}

func preReceiveOptionalScriptData(host CallBack, command Word, kind Value, name string, hasName bool) {
	if receiver, ok := host.(OptionalScriptDataReceiver); ok {
		receiver.PreReceiveOptionalScriptData(command, kind, name, hasName)
		return
	}
	host.PreReceiveScriptData(command, kind, name)
}

func getSkipFlags(host CallBack) SkipFlags {
	if holder, ok := host.(SkipFlagHolder); ok {
		return holder.GetSkipFlags()
	}
	return SkipFlags{}
}

func setSkipFlags(host CallBack, flags SkipFlags) {
	if holder, ok := host.(SkipFlagHolder); ok {
		holder.SetSkipFlags(flags)
	}
}

func clearSkipFlags(host CallBack) {
	if holder, ok := host.(SkipFlagHolder); ok {
		holder.SetSkipFlags(SkipFlags{})
	}
}
