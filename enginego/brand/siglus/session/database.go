// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL.DATABASE 表单（对应 Rust runtime/forms/database.rs）。
//
// 数据库文件按 Rust tables.rs 装载：Gameexe 的 #DATABASE.nnn 给出名字，
// 文件名是名字直接拼 ".dbs"，在当前 Select.ini append 起的 dat/ 目录里
// 找。槽位与配置序号一一对应——某个 .dbs 读失败只留空槽，不移位后面
// 的序号。GET_DATA 的元素引用按位置（或具名 arg id）对应列号，逐个用
// assignToChain 写回，列类型决定写整数还是字符串。

import (
	"os"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

func compositeDbOpKey(dbNo, op int32) int32 {
	return ((dbNo & 0x7fff) << 16) ^ (op & 0xffff)
}

// ensureDatabasesLoaded 懒装载全部 DATABASE 表（只尝试一次）。
func (h *hostBridge) ensureDatabasesLoaded() {
	if h.forms.databasesLoaded {
		return
	}
	h.forms.databasesLoaded = true
	h.forms.databases = nil
	if h.s == nil || h.s.gameexe == nil {
		return
	}
	cfg := h.s.gameexe
	cnt := cfg.IndexedCount("DATABASE")
	h.forms.databases = make([]*format.DBSDatabase, cnt)
	// Databases are bound to the startup tables even when a save later
	// changes the active scene pack.
	roots := resource.AppendRoots(h.s.root, h.s.appendEntries, "")
	for i := 0; i < cnt; i++ {
		name := ""
		if v, ok := cfg.GetIndexedUnquoted("DATABASE", i); ok {
			name = v
		} else if v, ok := cfg.GetIndexedFieldUnquoted("DATABASE", i, "FILE"); ok {
			name = v
		} else if v, ok := cfg.GetIndexedFieldUnquoted("DATABASE", i, "NAME"); ok {
			name = v
		}
		if name == "" {
			continue
		}
		filePath := resource.Find(h.s.root, roots, "dat", name+".dbs", nil)
		if filePath == "" {
			core.Logf("siglus: DATABASE.%d file %q not found under dat/", i, name+".dbs")
			continue
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			core.Logf("siglus: DATABASE.%d read %s: %v", i, filePath, err)
			continue
		}
		db, err := format.DBSDatabaseFromBytes(raw)
		if err != nil {
			core.Logf("siglus: DATABASE.%d parse %s: %v", i, filePath, err)
			continue
		}
		h.forms.databases[i] = db
	}
}

// pushUnloadedDatabaseResult 复刻 Rust 的未装载结果：GET_STR 推空串、
// GET_DATA 不推、FIND_* 推 -1，其余推 0。
func (h *hostBridge) pushUnloadedDatabaseResult(dbOp int32) {
	switch dbOp {
	case vm.ELM_DATABASE_GET_STR:
		h.StackPush(vm.StrValue(""))
	case vm.ELM_DATABASE_GET_DATA:
		// 没有可拷贝的目标引用，也不产生返回值。
	case vm.ELM_DATABASE_FIND_NUM, vm.ELM_DATABASE_FIND_STR, vm.ELM_DATABASE_FIND_STR_REAL:
		h.StackPush(vm.IntValue(-1))
	default:
		h.StackPush(vm.IntValue(0))
	}
}

// databaseGetData 把一行各列写回元素引用（列号 = 位置计数或具名 id）。
func (h *hostBridge) databaseGetData(db *format.DBSDatabase, itemCallNo int32, refs []vm.Value) {
	var positional int32
	for _, arg := range refs {
		chain, isRef := arg.AsElement()
		var explicit int32
		hasExplicit := false
		if arg.Kind == vm.VNamed {
			if c, ok := arg.Unwrap().AsElement(); ok {
				chain, isRef = c, true
				explicit, hasExplicit = arg.Name, true
			}
		}
		if !isRef {
			positional++
			continue
		}
		colCallNo := positional
		if hasExplicit {
			colCallNo = explicit
		}
		positional++
		switch db.CheckColumnNo(colCallNo) {
		case 1:
			if v, ok, err := db.GetDataInt(itemCallNo, colCallNo); err == nil && ok {
				h.assignToChain(chain, vm.IntValue(int64(v)))
			} else {
				h.assignToChain(chain, vm.IntValue(0))
			}
		case 2:
			if v, ok, err := db.GetDataStr(itemCallNo, colCallNo); err == nil && ok {
				h.assignToChain(chain, vm.StrValue(v))
			} else {
				h.assignToChain(chain, vm.StrValue(""))
			}
		default:
			h.assignToChain(chain, vm.IntValue(0))
		}
	}
}

// databaseCommand 处理 GLOBAL.DATABASE（chain[0]=ELM_GLOBAL_DATABASE）。
func (h *hostBridge) databaseCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if !h.ensureForms() {
		return false
	}
	chain = stripFMGlobalChain(chain)
	if len(chain) < 2 {
		return false
	}
	formID := uint32(normalizeChainHead(chain))
	op := chain[1]

	if op == vm.ELM_DATABASELIST_GET_SIZE {
		h.ensureDatabasesLoaded()
		size := int64(len(h.forms.databases))
		if h.forms.databasesOff {
			size = 0
		}
		h.StackPush(vm.IntValue(size))
		return true
	}

	if op != vm.ElmArray {
		h.storeOrPushProp(formID, op, meta, args)
		return true
	}
	if len(chain) < 4 {
		h.StackPush(vm.IntValue(0))
		return true
	}
	dbNo, dbOp := chain[2], chain[3]
	if dbNo < 0 || h.forms.databasesOff {
		h.pushUnloadedDatabaseResult(dbOp)
		return true
	}
	h.ensureDatabasesLoaded()
	if int(dbNo) >= len(h.forms.databases) || h.forms.databases[dbNo] == nil {
		h.pushUnloadedDatabaseResult(dbOp)
		return true
	}
	db := h.forms.databases[dbNo]

	switch dbOp {
	case vm.ELM_DATABASE_GET_NUM:
		v, ok, err := db.GetDataInt(int32(intArg(args, 0)), int32(intArg(args, 1)))
		if err != nil || !ok {
			v = 0
		}
		h.StackPush(vm.IntValue(int64(v)))
	case vm.ELM_DATABASE_GET_STR:
		v, ok, err := db.GetDataStr(int32(intArg(args, 0)), int32(intArg(args, 1)))
		if err != nil || !ok {
			v = ""
		}
		h.StackPush(vm.StrValue(v))
	case vm.ELM_DATABASE_GET_DATA:
		var refs []vm.Value
		if len(args) > 1 {
			refs = args[1:]
		}
		h.databaseGetData(db, int32(intArg(args, 0)), refs)
	case vm.ELM_DATABASE_CHECK_ITEM:
		h.StackPush(vm.IntValue(int64(db.CheckItemNo(int32(intArg(args, 0))))))
	case vm.ELM_DATABASE_CHECK_COLUMN:
		h.StackPush(vm.IntValue(int64(db.CheckColumnNo(int32(intArg(args, 0))))))
	case vm.ELM_DATABASE_FIND_NUM:
		v, err := db.FindNum(int32(intArg(args, 0)), int32(intArg(args, 1)))
		if err != nil {
			v = -1
		}
		h.StackPush(vm.IntValue(int64(v)))
	case vm.ELM_DATABASE_FIND_STR:
		v, err := db.FindStr(int32(intArg(args, 0)), stringArg(args, 1))
		if err != nil {
			v = -1
		}
		h.StackPush(vm.IntValue(int64(v)))
	case vm.ELM_DATABASE_FIND_STR_REAL:
		v, err := db.FindStrReal(int32(intArg(args, 0)), stringArg(args, 1))
		if err != nil {
			v = -1
		}
		h.StackPush(vm.IntValue(int64(v)))
	default:
		h.storeOrPushProp(formID, compositeDbOpKey(dbNo, dbOp), meta, args)
	}
	return true
}
