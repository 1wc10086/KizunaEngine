package runtime

import (
	"sort"
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/script"
)

// InventoryVariable is a script variable resolved to its numeric id.
type InventoryVariable struct {
	ID    script.Word
	Value script.Value
}

// InventoryReadVariable resolves a variable by the game's original byte name.
type InventoryReadVariable func(name string) (InventoryVariable, bool)

// InventoryVariableWrite is one expected-value-guarded write.
type InventoryVariableWrite struct {
	ID       script.Word
	Expected script.Value
	Value    script.Value
}

// InventoryPurchase is a planned item purchase.
type InventoryPurchase struct {
	ItemID script.Value
	Writes []InventoryVariableWrite
}

// InventoryCell is one grid cell rectangle.
type InventoryCell struct{ X, Y, W, H script.Value }

// InventoryLayout is the shared item/shop grid configuration.
type InventoryLayout struct {
	Columns, Rows  script.Value
	StepX, StepY   script.Value
	First          InventoryCell
	PrintNames     bool
	LowCursor      bool
	PrintPlateItem bool
	NoItemAsset    string
	PlateAsset     string
	CursorAsset    string
	Categories     [][]script.Value
}

// PerPage returns columns*rows.
func (l *InventoryLayout) PerPage() script.Value { return l.Columns * l.Rows }

// Cell returns the rectangle for a filtered index, or the zero cell for a
// negative index.
func (l *InventoryLayout) Cell(filteredIndex script.Value) InventoryCell {
	if filteredIndex < 0 {
		return InventoryCell{}
	}
	slot := filteredIndex % l.PerPage()
	return InventoryCell{
		X: l.First.X + (slot%l.Columns)*l.StepX,
		Y: l.First.Y + (slot/l.Columns)*l.StepY,
		W: l.First.W,
		H: l.First.H,
	}
}

// ItemVariant is one named item description variant.
type ItemVariant struct {
	Name        string
	Description []string
}

// ItemEntry is one row of haveItem.xtx.
type ItemEntry struct {
	ID, Serial, Type script.Value
	AvailabilityVar  string
	Filename         string
	Variants         []ItemVariant
}

// ItemRow is one item resolved against live variables.
type ItemRow struct {
	ID, Serial, Type, Position, Availability, Variant script.Value
	Cell                                              InventoryCell
	DetailSelectable                                  bool
	Name                                              string
	Asset                                             string
	Description                                       []string
}

// ItemPage is one filtered page of items.
type ItemPage struct {
	Category, Page, PageCount script.Value
	Rows                      []ItemRow
}

// ShopSetup is the shop.xtx configuration.
type ShopSetup struct {
	Layout           InventoryLayout
	CanSelectLimit   bool
	CanSelectNoPoint bool
	PrintNew         bool
	PrintSoldOut     bool
	PointVar         string
	HiddenName       string
	NewAsset         string
	SoldOutAsset     string
	SeenVars         []string
}

// ShopEntry is one row of shopItem data.
type ShopEntry struct {
	ID, Serial, Type, Limit script.Value
	Price                   script.Value
	HasPrice                bool
	Name                    string
	Filename                string
	AppearVar               string
	TargetVar               string
	Description             []string
}

// ShopRow is one shop item resolved against live variables.
type ShopRow struct {
	ID, Serial, Type, Position, Appearance, Owned, Limit script.Value
	Price                                                script.Value
	HasPrice                                             bool
	Cell                                                 InventoryCell
	SoldOut                                              bool
	IsNew                                                bool
	DetailSelectable                                     bool
	PurchaseEnabled                                      bool
	Name                                                 string
	Asset                                                string
	Description                                          []string
}

// ShopPage is one filtered page of shop items.
type ShopPage struct {
	Category, Page, PageCount, Balance script.Value
	Rows                               []ShopRow
}

const (
	inventoryMaxRecords     = 16384
	inventoryMaxDescription = 16
	inventoryMaxVariants    = 15
)

func inventoryDecimal(token string) (script.Value, bool) {
	if token == "" {
		return 0, false
	}
	if token[0] == '+' {
		token = token[1:]
		if token == "" || token[0] < '0' || token[0] > '9' {
			return 0, false
		}
	}
	at := 0
	negative := false
	if at < len(token) && token[at] == '-' {
		negative = true
		at++
	}
	start := at
	var value int64
	for ; at < len(token) && token[at] >= '0' && token[at] <= '9'; at++ {
		value = value*10 + int64(token[at]-'0')
		if value > 1<<31 {
			return 0, false
		}
	}
	if at != len(token) || at == start {
		return 0, false
	}
	if negative {
		value = -value
	}
	if value < -1<<31 || value > 1<<31-1 {
		return 0, false
	}
	return script.Value(value), true
}

func inventoryRequiredNumber(token string) (script.Value, error) {
	value, ok := inventoryDecimal(token)
	if !ok {
		return 0, inventoryError("Invalid item record number")
	}
	return value, nil
}

// InventoryRecords is the %-record token reader shared by item and shop data.
type InventoryRecords struct {
	text   string
	cursor int
	token  string
	has    bool
}

// NewInventoryRecords primes the reader with its first token.
func NewInventoryRecords(text string) (*InventoryRecords, error) {
	records := &InventoryRecords{text: text}
	token, ok, err := BoundedNameToken(text, &records.cursor)
	if err != nil {
		return nil, err
	}
	records.token, records.has = token, ok
	return records, nil
}

// Record consumes the next %-record marker and returns its serial field.
func (r *InventoryRecords) Record() (string, bool, error) {
	if !r.has {
		return "", false, nil
	}
	if r.token == "" || r.token[0] != '%' {
		return "", false, inventoryError("Missing item record marker")
	}
	serial := r.token[1:]
	if err := r.advance(); err != nil {
		return "", false, err
	}
	return serial, true, nil
}

// Field consumes one non-marker token, or reports the end of the record.
func (r *InventoryRecords) Field() (string, bool, error) {
	if !r.has || (r.token != "" && r.token[0] == '%') {
		return "", false, nil
	}
	result := r.token
	if err := r.advance(); err != nil {
		return "", false, err
	}
	return result, true, nil
}

// Required consumes a field or fails.
func (r *InventoryRecords) Required() (string, error) {
	result, ok, err := r.Field()
	if err != nil {
		return "", err
	}
	if !ok {
		return "", inventoryError("Incomplete item record")
	}
	return result, nil
}

func (r *InventoryRecords) advance() error {
	token, ok, err := BoundedNameToken(r.text, &r.cursor)
	if err != nil {
		return err
	}
	r.token, r.has = token, ok
	return nil
}

func inventoryAsset(name string) string {
	if name == "" {
		return ""
	}
	return normalizeCP932Path("sys/" + name)
}

func addInventoryDescription(lines *[]string, text string) {
	// The @ row is blank and still occupies a configured line position.
	if len(*lines) < inventoryMaxDescription {
		if text != "" && text[0] == '@' {
			*lines = append(*lines, "")
		} else {
			*lines = append(*lines, text)
		}
	}
}

func readInventoryVariable(read InventoryReadVariable, name string, sentinel bool) (InventoryVariable, bool) {
	if read == nil || name == "" || (sentinel && name[0] == '@') {
		return InventoryVariable{}, false
	}
	return read(name)
}

func inventoryVariableValue(variable InventoryVariable, ok bool) script.Value {
	if !ok {
		return 0
	}
	return variable.Value
}

func inventoryWritable(variable InventoryVariable, ok bool) bool {
	return ok && variable.ID < 32768
}

func parseInventoryLayout(setup *NameListSetup, shop bool) (InventoryLayout, error) {
	result := InventoryLayout{
		Columns:        4,
		Rows:           3,
		StepX:          80,
		StepY:          60,
		First:          InventoryCell{X: 100, Y: 100, W: 80, H: 60},
		PrintPlateItem: true,
	}
	result.Columns = setup.Integer("itemBlockX", 4)
	result.Rows = setup.Integer("itemBlockY", 3)
	if result.Columns <= 0 || result.Rows <= 0 || result.Columns > 256 || result.Rows > 256 {
		return result, inventoryError("Invalid item grid size")
	}
	coordinate := func(key string, fallback script.Value) (script.Value, error) {
		value := setup.Integer(key, fallback)
		if value < -1000000 || value > 1000000 {
			return 0, inventoryError("Item grid coordinate exceeds limit")
		}
		return value, nil
	}
	var err error
	if result.First.X, err = coordinate("itemPrintX", 100); err != nil {
		return result, err
	}
	if result.First.Y, err = coordinate("itemPrintY", 100); err != nil {
		return result, err
	}
	if result.First.W, err = coordinate("itemSizeX", 80); err != nil {
		return result, err
	}
	if result.First.H, err = coordinate("itemSizeY", 60); err != nil {
		return result, err
	}
	if result.First.W <= 0 || result.First.H <= 0 {
		return result, inventoryError("Invalid item cell size")
	}
	if result.StepX, err = coordinate("itemPrintNextX", result.First.W); err != nil {
		return result, err
	}
	if result.StepY, err = coordinate("itemPrintNextY", result.First.H); err != nil {
		return result, err
	}
	result.PrintNames = setup.Integer("itemNamePrintFlag", 0) != 0
	result.LowCursor = setup.Integer("lowCursor", 0) != 0
	result.PrintPlateItem = setup.Integer("plateItemPrintFlag", 1) != 0
	noItem, _ := setup.Field("filenameNoItem")
	if noItem == "" {
		if shop {
			noItem = "ta_noshopitem"
		} else {
			noItem = "ta_noitem"
		}
	}
	result.NoItemAsset = inventoryAsset(noItem)
	plate, _ := setup.Field("filenamePlate")
	if plate == "" {
		if shop {
			plate = "ta_shopitem_plate"
		} else {
			plate = "ta_haveitem_plate"
		}
	}
	result.PlateAsset = inventoryAsset(plate)
	if setup.Integer("useCursorPic", 0) != 0 {
		cursor, _ := setup.Field("filenameCursor")
		if cursor == "" {
			if shop {
				cursor = "ta_shopitem_cursor"
			} else {
				cursor = "ta_haveitem_cursor"
			}
		}
		result.CursorAsset = inventoryAsset(cursor)
	}
	categoryCount := setup.Integer("itemTypeNumber", 1)
	if categoryCount < 1 || categoryCount > 256 {
		return result, inventoryError("Invalid item category count")
	}
	result.Categories = make([][]script.Value, int(categoryCount))
	for group := script.Value(0); group < categoryCount; group++ {
		suffix := strconv.FormatInt(int64(group)+1, 10)
		count := clampValue(setup.Integer("itemTypeDataNumber"+suffix, 1), 0, 256)
		types := result.Categories[group]
		for i := script.Value(1); i <= count; i++ {
			types = append(types, setup.Integer("itemTypeData"+suffix+"_"+strconv.FormatInt(int64(i), 10), group+1))
		}
		sort.Slice(types, func(a, b int) bool { return types[a] < types[b] })
		result.Categories[group] = types
	}
	return result, nil
}

func inventoryInCategory(layout *InventoryLayout, category, kind script.Value) bool {
	if category < 0 || int(category) >= len(layout.Categories) {
		return false
	}
	types := layout.Categories[category]
	index := sort.Search(len(types), func(i int) bool { return types[i] >= kind })
	return index < len(types) && types[index] == kind
}

func inventoryPageCount(layout *InventoryLayout, category script.Value, count int) script.Value {
	if category < 0 || int(category) >= len(layout.Categories) {
		return 0
	}
	size := script.Value(count)
	return maxValue(1, (size+layout.PerPage()-1)/layout.PerPage())
}

func inventorySignedBits(bits script.Word) script.Value {
	value := int64(bits)
	if bits > 1<<31-1 {
		value -= 0x100000000
	}
	return script.Value(value)
}

// ItemCatalog reads init/printItem.xtx plus nya/haveItem.xtx.
type ItemCatalog struct {
	layout  InventoryLayout
	suffix  string
	entries []ItemEntry
}

// NewItemCatalog loads the item catalogue; missing files leave it
// unconfigured.
func NewItemCatalog(root string, encode FilenameEncoder) (*ItemCatalog, error) {
	catalog := &ItemCatalog{}
	config, err := Find(root, "init", "printItem.xtx", encode)
	if err != nil {
		return nil, err
	}
	if config == "" {
		return catalog, nil
	}
	path := assetFindFile(root, "nya", "haveItem.xtx", encode)
	if path == "" {
		return catalog, nil
	}
	settings, err := ReadText(config)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(settings)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	catalog.layout, err = parseInventoryLayout(setup, false)
	if err != nil {
		return nil, err
	}
	catalog.suffix, _ = setup.Field("suffix")
	if catalog.suffix == "" {
		catalog.suffix = "_2"
	}
	data, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	input, err := NewInventoryRecords(data)
	if err != nil {
		return nil, err
	}
	for {
		serial, ok, err := input.Record()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if len(catalog.entries) >= inventoryMaxRecords {
			return nil, inventoryError("Item catalogue exceeds record limit")
		}
		var entry ItemEntry
		entry.ID = script.Value(len(catalog.entries))
		if entry.Serial, err = inventoryRequiredNumber(serial); err != nil {
			return nil, err
		}
		kind, err := input.Required()
		if err != nil {
			return nil, err
		}
		if entry.Type, err = inventoryRequiredNumber(kind); err != nil {
			return nil, err
		}
		if entry.AvailabilityVar, err = input.Required(); err != nil {
			return nil, err
		}
		if entry.Filename, err = input.Required(); err != nil {
			return nil, err
		}
		first, err := input.Required()
		if err != nil {
			return nil, err
		}
		entry.Variants = append(entry.Variants, ItemVariant{Name: first})
		for {
			token, ok, err := input.Field()
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			if token != "" && token[0] == '!' {
				if len(entry.Variants) >= inventoryMaxVariants {
					return nil, inventoryError("Item has too many variants")
				}
				entry.Variants = append(entry.Variants, ItemVariant{Name: token[1:]})
			} else {
				addInventoryDescription(&entry.Variants[len(entry.Variants)-1].Description, token)
			}
		}
		catalog.entries = append(catalog.entries, entry)
	}
	return catalog, nil
}

// Configured reports whether any item was loaded.
func (c *ItemCatalog) Configured() bool { return len(c.entries) != 0 }

// Setup returns the grid layout.
func (c *ItemCatalog) Setup() InventoryLayout { return c.layout }

// CategoryCount returns the configured category count, or 0 when
// unconfigured.
func (c *ItemCatalog) CategoryCount() int {
	if !c.Configured() {
		return 0
	}
	return len(c.layout.Categories)
}

// PerPage returns the grid capacity.
func (c *ItemCatalog) PerPage() script.Value { return c.layout.PerPage() }

// Entry returns an item by id, or nil.
func (c *ItemCatalog) Entry(id script.Value) *ItemEntry {
	if id < 0 || int(id) >= len(c.entries) {
		return nil
	}
	return &c.entries[id]
}

func (c *ItemCatalog) categoryIDs(category script.Value) []script.Value {
	var ids []script.Value
	for _, entry := range c.entries {
		if inventoryInCategory(&c.layout, category, entry.Type) {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

// Page resolves one filtered item page against live variables.
func (c *ItemCatalog) Page(category, pageIndex script.Value, read InventoryReadVariable) ItemPage {
	view := ItemPage{Category: category, Page: pageIndex}
	if !c.Configured() {
		return view
	}
	ids := c.categoryIDs(category)
	view.PageCount = inventoryPageCount(&c.layout, category, len(ids))
	if pageIndex < 0 || pageIndex >= view.PageCount {
		return view
	}
	begin := pageIndex * c.PerPage()
	end := begin + c.PerPage()
	if end > script.Value(len(ids)) {
		end = script.Value(len(ids))
	}
	for position := begin; position < end; position++ {
		item := c.Entry(ids[position])
		if item == nil {
			continue
		}
		availability, availabilityOK := readInventoryVariable(read, item.AvailabilityVar, false)
		value := inventoryVariableValue(availability, availabilityOK)
		selected := script.Value(1)
		if value >= 1 && int(value) <= len(item.Variants) {
			selected = value
		}
		variant := item.Variants[selected-1]
		picture := c.layout.NoItemAsset
		if value > 0 {
			name := item.Filename
			if value != 1 {
				name += c.suffix
			}
			picture = inventoryAsset(name)
		}
		view.Rows = append(view.Rows, ItemRow{
			ID: item.ID, Serial: item.Serial, Type: item.Type, Position: position,
			Availability: value, Variant: selected, Cell: c.layout.Cell(position),
			DetailSelectable: value > 0, Name: variant.Name, Asset: picture,
			Description: append([]string(nil), variant.Description...),
		})
	}
	return view
}

// ShopVisit is the per-view "new" mark cache.
type ShopVisit struct {
	SeenByRecord []byte
}

// ShopCatalog reads init/shop.xtx plus shopItem data.
type ShopCatalog struct {
	setup   ShopSetup
	entries []ShopEntry
}

// NewShopCatalog loads the shop catalogue; missing files leave it
// unconfigured.
func NewShopCatalog(root string, encode FilenameEncoder) (*ShopCatalog, error) {
	catalog := &ShopCatalog{}
	config, err := Find(root, "init", "shop.xtx", encode)
	if err != nil {
		return nil, err
	}
	if config == "" {
		return catalog, nil
	}
	settings, err := ReadText(config)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(settings)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	encrypted := setup.Integer("angouFlag", 1) != 0
	folder := "nnndir"
	dataName := "shopItem.txt"
	if encrypted {
		folder = "nya"
		dataName = "shopItem.fxf"
	}
	path := assetFindFile(root, folder, dataName, encode)
	if path == "" {
		return catalog, nil
	}
	if catalog.setup.Layout, err = parseInventoryLayout(setup, true); err != nil {
		return nil, err
	}
	catalog.setup.CanSelectLimit = setup.Integer("canSelectLimit", 0) != 0
	catalog.setup.CanSelectNoPoint = setup.Integer("canSelectNoPoint", 0) != 0
	catalog.setup.PrintNew = setup.Integer("newMarkPrintFlag", 0) != 0
	catalog.setup.PrintSoldOut = setup.Integer("soldOutPrintFlag", 0) != 0
	catalog.setup.PointVar, _ = setup.Field("pointVarName")
	if catalog.setup.PointVar == "" {
		catalog.setup.PointVar = "\x83\x51\x81\x5b\x83\x80\x93\xe0\x83\x7c\x83\x43\x83\x93\x83\x67"
	}
	catalog.setup.HiddenName, _ = setup.Field("notAppearName")
	if catalog.setup.HiddenName == "" {
		catalog.setup.HiddenName = "ta_noshopitem"
	}
	newMark, _ := setup.Field("filenameNewMark")
	catalog.setup.NewAsset = inventoryAsset(newMark)
	soldOut, _ := setup.Field("filenameSoldOut")
	catalog.setup.SoldOutAsset = inventoryAsset(soldOut)

	data, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	input, err := NewInventoryRecords(data)
	if err != nil {
		return nil, err
	}
	for {
		serial, ok, err := input.Record()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if len(catalog.entries) >= inventoryMaxRecords {
			return nil, inventoryError("Shop catalogue exceeds record limit")
		}
		var entry ShopEntry
		entry.ID = script.Value(len(catalog.entries))
		if entry.Serial, err = inventoryRequiredNumber(serial); err != nil {
			return nil, err
		}
		kind, err := input.Required()
		if err != nil {
			return nil, err
		}
		if entry.Type, err = inventoryRequiredNumber(kind); err != nil {
			return nil, err
		}
		price, err := input.Required()
		if err != nil {
			return nil, err
		}
		entry.Price, entry.HasPrice = inventoryDecimal(price)
		limit, err := input.Required()
		if err != nil {
			return nil, err
		}
		if entry.Limit, err = inventoryRequiredNumber(limit); err != nil {
			return nil, err
		}
		if entry.Name, err = input.Required(); err != nil {
			return nil, err
		}
		if entry.Filename, err = input.Required(); err != nil {
			return nil, err
		}
		if entry.AppearVar, err = input.Required(); err != nil {
			return nil, err
		}
		if entry.TargetVar, err = input.Required(); err != nil {
			return nil, err
		}
		for {
			line, ok, err := input.Field()
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			addInventoryDescription(&entry.Description, line)
		}
		catalog.entries = append(catalog.entries, entry)
	}
	seenCount := (len(catalog.entries) + 31) / 32
	catalog.setup.SeenVars = make([]string, seenCount)
	for i := 0; i < seenCount; i++ {
		catalog.setup.SeenVars[i], _ = setup.Field("appearVar" + strconv.Itoa(i+1))
	}
	return catalog, nil
}

// Configured reports whether any shop item was loaded.
func (c *ShopCatalog) Configured() bool { return len(c.entries) != 0 }

// Setup returns the shop configuration.
func (c *ShopCatalog) Setup() ShopSetup { return c.setup }

// CategoryCount returns the configured category count, or 0 when
// unconfigured.
func (c *ShopCatalog) CategoryCount() int {
	if !c.Configured() {
		return 0
	}
	return len(c.setup.Layout.Categories)
}

// PerPage returns the grid capacity.
func (c *ShopCatalog) PerPage() script.Value { return c.setup.Layout.PerPage() }

// Entry returns a shop item by id, or nil.
func (c *ShopCatalog) Entry(id script.Value) *ShopEntry {
	if id < 0 || int(id) >= len(c.entries) {
		return nil
	}
	return &c.entries[id]
}

// Begin primes the new-mark cache from the appear variables.
func (c *ShopCatalog) Begin(read InventoryReadVariable) ShopVisit {
	visit := ShopVisit{SeenByRecord: make([]byte, len(c.entries))}
	for i := range visit.SeenByRecord {
		visit.SeenByRecord[i] = 1
	}
	for i := 0; i < len(c.setup.SeenVars); i++ {
		variable, ok := readInventoryVariable(read, c.setup.SeenVars[i], false)
		if !ok {
			continue
		}
		count := len(c.entries) - i*32
		if count > 32 {
			count = 32
		}
		for bit := 0; bit < count; bit++ {
			visit.SeenByRecord[i*32+bit] = byte(script.Word(variable.Value)>>uint(bit)) & 1
		}
	}
	return visit
}

func (c *ShopCatalog) categoryIDs(category script.Value) []script.Value {
	var ids []script.Value
	for _, entry := range c.entries {
		if inventoryInCategory(&c.setup.Layout, category, entry.Type) {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

type shopState struct {
	Appearance       script.Value
	Target           InventoryVariable
	HasTarget        bool
	SoldOut          bool
	DetailSelectable bool
	BalanceAfter     script.Value
	HasBalanceAfter  bool
}

func (c *ShopCatalog) state(item *ShopEntry, balance InventoryVariable, balanceOK bool,
	read InventoryReadVariable) shopState {
	var result shopState
	appearance, appearanceOK := readInventoryVariable(read, item.AppearVar, true)
	result.Appearance = inventoryVariableValue(appearance, appearanceOK)
	result.Target, result.HasTarget = readInventoryVariable(read, item.TargetVar, true)
	owned := inventoryVariableValue(result.Target, result.HasTarget)
	result.SoldOut = result.HasTarget && item.Limit > 0 && owned >= item.Limit
	affordable := item.HasPrice && balanceOK && balance.Value >= item.Price
	result.DetailSelectable = result.Appearance > 0 && (!result.SoldOut || c.setup.CanSelectLimit) &&
		(!item.HasPrice || affordable || c.setup.CanSelectNoPoint)
	if result.Appearance > 0 && affordable && !result.SoldOut && inventoryWritable(balance, balanceOK) &&
		inventoryWritable(result.Target, result.HasTarget) && owned < 1<<31-1 {
		alias := balance.ID == result.Target.ID
		// The PC reloads the balance after incrementing the item quantity.
		if !alias || balance.Value == owned {
			points := int64(balance.Value) - int64(item.Price)
			if alias {
				points++
			}
			if points <= 1<<31-1 {
				result.BalanceAfter = script.Value(points)
				result.HasBalanceAfter = true
			}
		}
	}
	return result
}

// Page resolves one filtered shop page against live variables.
func (c *ShopCatalog) Page(category, pageIndex script.Value, visit ShopVisit, read InventoryReadVariable) ShopPage {
	view := ShopPage{Category: category, Page: pageIndex}
	if !c.Configured() {
		return view
	}
	layout := &c.setup.Layout
	balance, balanceOK := readInventoryVariable(read, c.setup.PointVar, false)
	view.Balance = inventoryVariableValue(balance, balanceOK)
	ids := c.categoryIDs(category)
	view.PageCount = inventoryPageCount(layout, category, len(ids))
	if pageIndex < 0 || pageIndex >= view.PageCount {
		return view
	}
	begin := pageIndex * c.PerPage()
	end := begin + c.PerPage()
	if end > script.Value(len(ids)) {
		end = script.Value(len(ids))
	}
	for position := begin; position < end; position++ {
		item := c.Entry(ids[position])
		if item == nil {
			continue
		}
		status := c.state(item, balance, balanceOK, read)
		index := int(item.ID)
		newMark := index < len(visit.SeenByRecord) && visit.SeenByRecord[index] == 0
		picture := layout.NoItemAsset
		if status.Appearance > 0 {
			picture = inventoryAsset(item.Filename)
		}
		name := item.Name
		if status.Appearance == 0 {
			name = c.setup.HiddenName
		}
		view.Rows = append(view.Rows, ShopRow{
			ID: item.ID, Serial: item.Serial, Type: item.Type, Position: position,
			Appearance: status.Appearance, Owned: inventoryVariableValue(status.Target, status.HasTarget),
			Limit: item.Limit, Price: item.Price, HasPrice: item.HasPrice,
			Cell: layout.Cell(position), SoldOut: status.SoldOut, IsNew: newMark,
			DetailSelectable: status.DetailSelectable, PurchaseEnabled: status.HasBalanceAfter,
			Name: name, Asset: picture, Description: append([]string(nil), item.Description...),
		})
	}
	return view
}

// PlanSeen plans marking a shop row as seen. CCommonShop passes the position
// in the current filtered table.
func (c *ShopCatalog) PlanSeen(category, id script.Value, read InventoryReadVariable) (InventoryVariableWrite, bool) {
	item := c.Entry(id)
	if item == nil || !inventoryInCategory(&c.setup.Layout, category, item.Type) {
		return InventoryVariableWrite{}, false
	}
	balance, balanceOK := readInventoryVariable(read, c.setup.PointVar, false)
	if !c.state(item, balance, balanceOK, read).DetailSelectable {
		return InventoryVariableWrite{}, false
	}
	ids := c.categoryIDs(category)
	position := -1
	for i, candidate := range ids {
		if candidate == id {
			position = i
			break
		}
	}
	if position < 0 || position/32 >= len(c.setup.SeenVars) {
		return InventoryVariableWrite{}, false
	}
	flag, ok := readInventoryVariable(read, c.setup.SeenVars[position/32], false)
	if !inventoryWritable(flag, ok) {
		return InventoryVariableWrite{}, false
	}
	bits := script.Word(flag.Value)
	next := bits | script.Word(1)<<uint(position%32)
	if next == bits {
		return InventoryVariableWrite{}, false
	}
	return InventoryVariableWrite{ID: flag.ID, Expected: flag.Value, Value: inventorySignedBits(next)}, true
}

// PlanPurchase plans the writes for buying a shop row.
func (c *ShopCatalog) PlanPurchase(category, id script.Value, read InventoryReadVariable) (InventoryPurchase, bool) {
	item := c.Entry(id)
	if item == nil || !inventoryInCategory(&c.setup.Layout, category, item.Type) {
		return InventoryPurchase{}, false
	}
	balance, balanceOK := readInventoryVariable(read, c.setup.PointVar, false)
	status := c.state(item, balance, balanceOK, read)
	if !status.HasBalanceAfter || !status.HasTarget {
		return InventoryPurchase{}, false
	}
	target := status.Target
	if target.ID == balance.ID {
		return InventoryPurchase{ItemID: id, Writes: []InventoryVariableWrite{
			{ID: target.ID, Expected: target.Value, Value: status.BalanceAfter},
		}}, true
	}
	return InventoryPurchase{ItemID: id, Writes: []InventoryVariableWrite{
		{ID: target.ID, Expected: target.Value, Value: target.Value + 1},
		{ID: balance.ID, Expected: balance.Value, Value: status.BalanceAfter},
	}}, true
}

func assetFindFile(root, folder, name string, encode FilenameEncoder) string {
	return resource.FindFile(resource.FindDirectory(root, folder, encode), name, encode)
}

type inventoryError string

func (e inventoryError) Error() string { return string(e) }
