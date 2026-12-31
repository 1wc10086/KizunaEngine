package runtime

import (
	"math"
	"strconv"

	"kizuna/enginego/brand/systemnnn/script"
)

// StatusKind selects the status, legacy party or modern party layout.
type StatusKind int

const (
	StatusKindStatus StatusKind = iota
	StatusKindLegacyParty
	StatusKindParty
)

// StatusAction is a status control action.
type StatusAction int

const (
	StatusActionChoose StatusAction = iota
	StatusActionMove
	StatusActionPreset
)

// StatusControl is one rendered status control.
type StatusControl struct {
	ID, Value script.Value
	Enabled   bool
	Checked   bool
}

// StatusVisit is the mutable per-view status state.
type StatusVisit struct {
	Places, Parameters, InitialData []script.Value
	Elapsed                         uint
}

// StatusBinding is one named variable binding with its fallback.
type StatusBinding struct {
	Key      string
	Variable string
	Fallback script.Value
}

// StatusCatalog parses the status/party name-list configuration.
type StatusCatalog struct {
	kind           StatusKind
	presets        script.Value
	effect         uint
	radio          bool
	displayData    bool
	localText      bool
	systemText     bool
	presetVar      string
	statusPrintVar string
	overlayModes   [50]bool
	places         []string
	parameters     []string
	extras         []string
	bindings       []StatusBinding
	loadErr        error
}

// NewStatusCatalog parses the status (party=false) or party (party=true)
// setup text plus the face configuration.
func NewStatusCatalog(party bool, setupText, faceText string) (*StatusCatalog, error) {
	catalog := &StatusCatalog{kind: StatusKindStatus, presets: 1}
	if setupText == "" {
		return catalog, nil
	}
	setup := NewNameListSetup(setupText)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	if party {
		if setup.Integer("oldVersion", 0) != 0 {
			catalog.kind = StatusKindLegacyParty
		} else {
			catalog.kind = StatusKindParty
		}
	}
	if catalog.kind == StatusKindLegacyParty {
		catalog.loadLegacy(setup)
		return catalog, catalog.loadErr
	}
	if setup.Integer("freePrintFlag", 0) != 0 {
		for i := 1; i < len(SystemModeNames); i++ {
			if SystemModeNames[i] != "" {
				catalog.overlayModes[i] = setup.Integer(SystemModeNames[i]+"IsFreePrint", 0) > 0
			}
		}
	}
	setsFallback := script.Value(1)
	if party {
		setsFallback = 0
	}
	sets := statusCount(setup, "setNumber", setsFallback)
	catalog.presets = maxValue(1, statusCount(setup, "setPlaceSetNumber", 1))
	catalog.presetVar, _ = setup.Field("setPlaceSelectVarName")
	catalog.radio = setup.Integer("useRadio", 0) != 0 && catalog.presets > 1
	for id := script.Value(1); id <= sets; id++ {
		name, _ := setup.Field("controlVarName" + strconv.FormatInt(int64(id), 10))
		catalog.places = append(catalog.places, name)
	}
	if party {
		face := NewNameListSetup(faceText)
		if err := face.Err(); err != nil {
			return nil, err
		}
		catalog.loadParty(face, setup, sets)
	} else {
		catalog.loadStatus(setup, sets)
	}
	return catalog, catalog.loadErr
}

// Configured reports whether any display data was recognized.
func (c *StatusCatalog) Configured() bool { return c.displayData }

// Kind returns the layout family.
func (c *StatusCatalog) Kind() StatusKind { return c.kind }

// LocalText reports whether local-encoded text is used.
func (c *StatusCatalog) LocalText() bool { return c.localText }

// SystemText reports whether system-encoded text is used.
func (c *StatusCatalog) SystemText() bool { return c.systemText }

// OverlayFor reports whether a mode gets a free-print overlay.
func (c *StatusCatalog) OverlayFor(mode RuntimeMode) bool {
	index := int(mode)
	return index >= 0 && index < len(c.overlayModes) && c.overlayModes[index]
}

// OverlayVisible evaluates the overlay condition against live variables.
func (c *StatusCatalog) OverlayVisible(visit StatusVisit, read InventoryReadVariable) bool {
	member := false
	for _, order := range visit.Places {
		if order > 0 {
			member = true
			break
		}
	}
	if c.kind == StatusKindStatus {
		return member
	}
	if statusReadValue(read, c.statusPrintVar) == 0 {
		return false
	}
	if member {
		return true
	}
	for _, variable := range c.extras {
		if statusReadValue(read, variable) == 0 {
			return true
		}
	}
	return false
}

// Bindings returns the named variable bindings.
func (c *StatusCatalog) Bindings() []StatusBinding { return c.bindings }

// Begin reads the initial visit values.
func (c *StatusCatalog) Begin(read InventoryReadVariable) StatusVisit {
	var visit StatusVisit
	c.loadPlaces(&visit, read)
	for _, variable := range c.parameters {
		visit.Parameters = append(visit.Parameters, statusReadValue(read, variable))
	}
	if c.kind != StatusKindParty {
		for _, binding := range c.bindings {
			visit.InitialData = append(visit.InitialData, statusReadValue(read, binding.Variable, binding.Fallback))
		}
	}
	return visit
}

// Refresh reloads party places from live variables.
func (c *StatusCatalog) Refresh(visit *StatusVisit, read InventoryReadVariable) {
	if c.kind == StatusKindParty {
		c.loadPlaces(visit, read)
	}
}

// Data returns one bound value: live for party, latched otherwise.
func (c *StatusCatalog) Data(visit StatusVisit, index int, read InventoryReadVariable) script.Value {
	if index < 0 || index >= len(c.bindings) {
		return 0
	}
	binding := c.bindings[index]
	if c.kind == StatusKindParty {
		return statusReadValue(read, binding.Variable, binding.Fallback)
	}
	if index >= len(visit.InitialData) {
		return 0
	}
	return visit.InitialData[index]
}

// Preset returns the valid selected preset, or 0.
func (c *StatusCatalog) Preset(read InventoryReadVariable) script.Value {
	value := statusReadValue(read, c.presetVar)
	if value >= 0 && value < c.presets {
		return value
	}
	return 0
}

// Controls lists the controls for a visit.
func (c *StatusCatalog) Controls(visit StatusVisit, read InventoryReadVariable) []StatusControl {
	var result []StatusControl
	add := func(variables []string, first, stride script.Value, valueAt func(int) script.Value, offSwitch bool) {
		for i := range variables {
			value := valueAt(i)
			_, enabled := statusBindingVariable(read, variables[i])
			checked := value > 0
			if offSwitch {
				checked = value <= 0
			}
			result = append(result, StatusControl{
				ID:      first + script.Value(i)*stride,
				Value:   value,
				Enabled: enabled,
				Checked: checked,
			})
		}
	}
	add(c.places, 1, 1, func(i int) script.Value { return visit.Places[i] }, false)
	add(c.parameters, -1, -1, func(i int) script.Value { return visit.Parameters[i] }, true)
	add(c.extras, -1001, -1, func(i int) script.Value { return statusReadValue(read, c.extras[i]) }, true)
	return result
}

// Advance advances the reveal clock by whole frames.
func (c *StatusCatalog) Advance(visit *StatusVisit, frames uint) {
	remaining := c.effect - visit.Elapsed
	step := frames
	if remaining < step {
		step = remaining
	}
	visit.Elapsed += step
}

// Progress returns the 0..100 reveal percentage.
func (c *StatusCatalog) Progress(visit StatusVisit) script.Value {
	if c.effect == 0 {
		return 100
	}
	return script.Value(uint64(100) * uint64(visit.Elapsed) / uint64(c.effect))
}

// Apply performs a control action. The boolean is false when the source
// returns no plan (as opposed to a successful empty plan).
func (c *StatusCatalog) Apply(visit *StatusVisit, action StatusAction, value script.Value,
	read InventoryReadVariable) ([]InventoryVariableWrite, bool) {
	if c.kind == StatusKindLegacyParty || visit.Elapsed < c.effect {
		return nil, false
	}
	if action == StatusActionPreset {
		variable, ok := statusBindingVariable(read, c.presetVar)
		if !c.radio || value < 0 || value >= c.presets {
			return nil, false
		}
		if !ok {
			return []InventoryVariableWrite{}, true
		}
		return []InventoryVariableWrite{{ID: variable.ID, Expected: variable.Value, Value: value}}, true
	}
	places := script.Value(len(c.places))
	if action == StatusActionMove {
		if value == 0 || value < -places || value > places {
			return nil, false
		}
		id := absValue(value) - 1
		if _, ok := statusBindingVariable(read, c.places[id]); !ok {
			return nil, false
		}
		place := &visit.Places[id]
		from := absValue(*place)
		to := from + 1
		if value < 0 {
			to = from - 1
		}
		other := -1
		for i, position := range visit.Places {
			if absValue(position) == to {
				other = i
				break
			}
		}
		if to < 1 || to > places || other < 0 {
			return nil, false
		}
		if *place < 0 {
			*place = -to
		} else {
			*place = to
		}
		if visit.Places[other] < 0 {
			visit.Places[other] = -from
		} else {
			visit.Places[other] = from
		}
	} else if value > 0 && value <= places {
		id := int(value - 1)
		if _, ok := statusBindingVariable(read, c.places[id]); !ok {
			return nil, false
		}
		visit.Places[id] = -visit.Places[id]
	} else if value < 0 && value >= -script.Value(len(c.parameters)) {
		id := int(-value - 1)
		next, ok := statusFlipped(visit.Parameters[id])
		if !ok {
			return nil, false
		}
		if _, ok := statusBindingVariable(read, c.parameters[id]); !ok {
			return nil, false
		}
		visit.Parameters[id] = next
		return statusWrites(c.parameters, visit.Parameters, read), true
	} else if value <= -1001 && value >= -1000-script.Value(len(c.extras)) {
		id := int(-value - 1001)
		variable, ok := statusBindingVariable(read, c.extras[id])
		if !ok {
			return nil, false
		}
		next, ok := statusFlipped(variable.Value)
		if !ok {
			return nil, false
		}
		result := statusWrites(c.places, visit.Places, read)
		result = append([]InventoryVariableWrite{{ID: variable.ID, Expected: variable.Value, Value: next}}, result...)
		return result, true
	} else {
		return nil, false
	}
	return statusWrites(c.places, visit.Places, read), true
}

const statusMaxFields = 256

func statusCount(setup *NameListSetup, key string, fallback script.Value) script.Value {
	return clampValue(setup.Integer(key, fallback), 0, statusMaxFields)
}

func statusBindingVariable(read InventoryReadVariable, variable string) (InventoryVariable, bool) {
	if variable == "" {
		return InventoryVariable{}, false
	}
	return read(variable)
}

func statusReadValue(read InventoryReadVariable, variable string, fallback ...script.Value) script.Value {
	value := script.Value(0)
	if len(fallback) != 0 {
		value = fallback[0]
	}
	if bound, ok := statusBindingVariable(read, variable); ok {
		return bound.Value
	}
	return value
}

func statusFlipped(value script.Value) (script.Value, bool) {
	if value < math.MinInt32+2 {
		return 0, false
	}
	return 1 - value, true
}

func absValue(value script.Value) script.Value {
	if value < 0 {
		return -value
	}
	return value
}

func (c *StatusCatalog) loadPlaces(visit *StatusVisit, read InventoryReadVariable) {
	sets := len(c.places)
	if len(visit.Places) != sets {
		visit.Places = make([]script.Value, sets)
	}
	for id := 1; id <= sets; id++ {
		index := id - 1
		value := statusReadValue(read, c.places[index])
		if value != 0 && value >= -script.Value(sets) && value <= script.Value(sets) {
			visit.Places[index] = value
		} else {
			visit.Places[index] = script.Value(id)
		}
	}
}

func statusWrites(variables []string, values []script.Value, read InventoryReadVariable) []InventoryVariableWrite {
	var result []InventoryVariableWrite
	for i := range variables {
		if variable, ok := statusBindingVariable(read, variables[i]); ok {
			result = append(result, InventoryVariableWrite{ID: variable.ID, Expected: variable.Value, Value: values[i]})
		}
	}
	return result
}

func (c *StatusCatalog) add(setup *NameListSetup, key string, fallback script.Value, always bool) bool {
	variable, ok := setup.Field(key)
	if ok || always {
		if len(c.bindings) >= 8192 {
			c.loadErr = statusError("Status variable bindings exceed the display limit")
			return false
		}
		value := ""
		if ok {
			value = variable
		}
		c.bindings = append(c.bindings, StatusBinding{Key: AsciiLower(key), Variable: value, Fallback: fallback})
	}
	return ok && variable != ""
}

func (c *StatusCatalog) displayIf(present bool) { c.displayData = c.displayData || present }

func (c *StatusCatalog) useText(kind script.Value) {
	c.localText = c.localText || kind == 2
	c.systemText = c.systemText || kind == 3
}

func (c *StatusCatalog) loadStatus(setup *NameListSetup, sets script.Value) {
	c.effect = uint(maxValue(0, setup.Integer("effectTime", 0)))
	for id := script.Value(1); id <= sets; id++ {
		tag := "set" + strconv.FormatInt(int64(id), 10)
		graphs := statusCount(setup, tag+"GraphNumber", 1)
		kind := setup.Integer(tag+"GraphType", 1)
		if kind < 1 || kind > 5 {
			continue
		}
		_, hasGraphNumber := setup.Field(tag + "GraphNumber")
		_, hasGraphType := setup.Field(tag + "GraphType")
		_, hasControl := setup.Field("controlVarName" + strconv.FormatInt(int64(id), 10))
		c.displayIf(graphs > 0 && (hasGraphNumber || hasGraphType || hasControl))
		for n := script.Value(1); n <= graphs; n++ {
			key := tag + "_" + strconv.FormatInt(int64(n), 10)
			added := c.add(setup, key+"VarName", 0, false)
			_, hasFilename := setup.Field(key + "filename")
			_, hasSizeX := setup.Field(key + "SizeX")
			c.displayIf(added || hasFilename || hasSizeX)
		}
	}
}

func (c *StatusCatalog) loadLegacy(setup *NameListSetup) {
	slots := statusCount(setup, "printNumber", 1)
	members := statusCount(setup, "partyNumber", slots)
	fields := statusCount(setup, "statusNumber", 1)
	extras := statusCount(setup, "etcNumber", 0)
	var types []script.Value
	kind := script.Value(1)
	for field := script.Value(1); field <= fields; field++ {
		kind = setup.Integer("status"+strconv.FormatInt(int64(field), 10)+"Type", kind)
		types = append(types, kind)
	}
	for slot := script.Value(1); slot <= slots; slot++ {
		c.add(setup, "print"+strconv.FormatInt(int64(slot), 10)+"Var", slot, true)
	}
	if slots > 0 && members > 0 {
		_, hasPlate := setup.Field("filenamePlate")
		c.displayIf(hasPlate)
		for member := script.Value(1); member <= members; member++ {
			key := "party" + strconv.FormatInt(int64(member), 10)
			_, hasFilename := setup.Field(key + "Filename")
			c.displayIf(hasFilename)
			for field := script.Value(1); field <= fields; field++ {
				columnType := types[field-1]
				param := key + "_" + strconv.FormatInt(int64(field), 10)
				// The legacy CheckNK also compares the zero-based member
				// against the status count.
				if columnType == 1 && member <= fields+1 {
					c.displayIf(c.add(setup, param+"Var", -1, false))
				}
				if columnType == 2 || columnType == 3 {
					c.useText(columnType)
					_, hasText := setup.Field(param + "textNumber")
					c.displayIf(hasText)
				}
			}
		}
	}
	for i := script.Value(1); i <= extras; i++ {
		key := "etc" + strconv.FormatInt(int64(i), 10)
		added := c.add(setup, key+"Var", 0, false)
		_, hasNumber := setup.Field(key + "suujiFilename")
		c.displayIf(added || hasNumber)
	}
}

func (c *StatusCatalog) loadParty(face, setup *NameListSetup, sets script.Value) {
	members := statusCount(face, "charaNumber", 1)
	texts := statusCount(face, "textNumber", 0)
	digits := statusCount(face, "suujiNumber", 0)
	bars := statusCount(face, "barNumber", 0)
	extras := statusCount(face, "etcNumber", 0)
	params := script.Value(1) + texts + digits + bars
	if params > statusMaxFields {
		params = statusMaxFields
	}
	for i := script.Value(1); i <= params; i++ {
		name, _ := setup.Field("paramOffVarName" + strconv.FormatInt(int64(i), 10))
		c.parameters = append(c.parameters, name)
	}
	c.statusPrintVar, _ = face.Field("statusPrintVarName")
	c.add(face, "statusPrintVarName", 0, false)
	c.add(face, "placeTypeVarName", 0, false)
	for i := script.Value(1); i <= members && sets > 0; i++ {
		id := strconv.FormatInt(int64(i), 10)
		_, hasFace := face.Field("filenameFace" + id + "_1")
		c.displayIf(c.add(face, "status"+id+"PlayerVarName", 0, false) || hasFace)
		c.add(face, "chara"+id+"VarName", 0, false)
		for n := script.Value(1); n <= texts; n++ {
			c.displayIf(c.add(face, "text"+strconv.FormatInt(int64(n), 10)+"_"+id+"VarName", 0, false))
		}
		for n := script.Value(1); n <= digits; n++ {
			c.displayIf(c.add(face, "data"+strconv.FormatInt(int64(n), 10)+"_"+id+"VarName", 0, false))
		}
		for n := script.Value(1); n <= bars; n++ {
			key := "bar" + strconv.FormatInt(int64(n), 10) + "_" + id
			c.displayIf(c.add(face, key+"VarName", 0, false))
			c.add(face, key+"MaxVarName", 100, true)
		}
	}
	if sets > 0 && members > 0 {
		_, hasPlate := face.Field("filenamePlate")
		c.displayIf(hasPlate)
		for n := script.Value(1); n <= texts; n++ {
			key := "text" + strconv.FormatInt(int64(n), 10)
			c.useText(face.Integer(key+"Type", 0))
			_, hasMessage := face.Field(key + "Message1_1")
			c.displayIf(hasMessage)
		}
	}
	for i := script.Value(1); i <= extras; i++ {
		key := "etc" + strconv.FormatInt(int64(i), 10)
		control, _ := setup.Field(key + "ControlVarName")
		c.extras = append(c.extras, control)
		_, hasPlate := face.Field(key + "PlateFilename")
		c.displayIf(c.add(face, key+"VarName", 0, false) || hasPlate)
	}
	if sets > 0 || extras > 0 {
		bound := func(variables []string) bool {
			for _, variable := range variables {
				if variable != "" {
					return true
				}
			}
			return false
		}
		c.displayIf(bound(c.places) || bound(c.parameters) || bound(c.extras))
	}
}

type statusError string

func (e statusError) Error() string { return string(e) }
