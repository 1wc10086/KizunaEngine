package vm

import (
	"fmt"
	"os"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	siglusformat "kizuna/enginego/brand/siglus/format"
)

func (m *Machine) loadDatabase(number int32) *siglusformat.DBSDatabase {
	if db, seen := m.databases[number]; seen {
		return db
	}
	name := m.Gameexe.StrOr(fmt.Sprintf("DATABASE.%03d", number), m.Gameexe.StrOr(fmt.Sprintf("DATABASE.%d", number), ""))
	var db *siglusformat.DBSDatabase
	if name != "" {
		if !strings.HasSuffix(strings.ToLower(name), ".dbs") {
			name += ".dbs"
		}
		path, ok := m.Sys.Resources.RootFile("dat/" + name)
		if !ok {
			path, ok = m.Sys.Resources.RootFile(name)
		}
		if ok {
			data, err := os.ReadFile(path)
			if err == nil {
				db, err = siglusformat.DBSDatabaseFromBytes(data)
			}
			if err != nil {
				m.Report(fmt.Sprintf("database %s: %v", name, err))
			}
		}
	}
	if m.databases == nil {
		m.databases = make(map[int32]*siglusformat.DBSDatabase)
	}
	m.databases[number] = db
	return db
}

func databaseCommand(m *Machine, command *format.Command) (Next, error) {
	number, err := m.IntParam(command, 0)
	if err != nil {
		return NextAdvance, err
	}
	db := m.loadDatabase(number)
	op := command.Op.Opcode
	item, err := m.IntParam(command, 1)
	if err != nil {
		return NextAdvance, err
	}
	switch op {
	case 300, 301:
		column, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		if len(command.Params) < 4 {
			return NextAdvance, fmt.Errorf("reallive: missing database output variable")
		}
		return NextAdvance, databaseWrite(m, db, item, column, &command.Params[3].Value, 1, op == 301)
	case 302:
		for index := 2; index < len(command.Params); index++ {
			pieces, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if len(pieces) < 2 {
				continue
			}
			column, err := m.EvalInt(&pieces[0])
			if err != nil {
				return NextAdvance, err
			}
			count := int32(1)
			if len(pieces) >= 3 {
				count, err = m.EvalInt(&pieces[2])
				if err != nil {
					return NextAdvance, err
				}
			}
			if err := databaseWrite(m, db, item, column, &pieces[1], count, pieces[1].IsString()); err != nil {
				return NextAdvance, err
			}
		}
	case 303, 304:
		m.Store = 0
		if db != nil {
			if op == 303 {
				m.Store = db.CheckItemNo(item)
			} else {
				m.Store = db.CheckColumnNo(item)
			}
		}
	case 305, 306, 307:
		m.Store = -1
		if db == nil {
			break
		}
		if op == 305 {
			value, err := m.IntParam(command, 2)
			if err != nil {
				return NextAdvance, err
			}
			m.Store, err = db.FindNum(item, value)
			return NextAdvance, err
		}
		value, err := m.StrParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		if op == 306 {
			m.Store, err = db.FindStr(item, value)
		} else {
			m.Store, err = db.FindStrReal(item, value)
		}
		return NextAdvance, err
	}
	return NextAdvance, nil
}

func databaseWrite(m *Machine, db *siglusformat.DBSDatabase, item, column int32, target *format.Expr, count int32, isString bool) error {
	if isString {
		first, err := m.StrTarget(target)
		if err != nil {
			return err
		}
		for i := int32(0); i < count; i++ {
			var value string
			if db != nil {
				value, _, err = db.GetDataStr(item, column+i)
				if err != nil {
					return err
				}
			}
			if err := m.WriteString(offsetStr(first, int(i)), value); err != nil {
				return err
			}
		}
		return nil
	}
	first, err := m.IntTarget(target)
	if err != nil {
		return err
	}
	for i := int32(0); i < count; i++ {
		var value int32
		if db != nil {
			value, _, err = db.GetDataInt(item, column+i)
			if err != nil {
				return err
			}
		}
		if err := m.SetTarget(offsetTarget(first, i), value); err != nil {
			return err
		}
	}
	return nil
}
