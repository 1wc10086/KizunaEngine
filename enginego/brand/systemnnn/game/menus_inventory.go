package game

// 本文件移植 PRINTITEM / SHOP 菜单：道具目录、商店目录、商品页、
// 购买与"已见"标记。

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// prepareItems 建立道具目录；结果缓存。
func (s *Session) prepareItems() bool {
	if !s.itemAvailable {
		return false
	}
	if s.itemCatalog != nil {
		return s.itemCatalog.Configured()
	}
	catalog, err := nnnruntime.NewItemCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("printItem.xtx: " + err.Error())
		s.itemAvailable = false
		return false
	}
	s.itemCatalog = catalog
	s.itemMusic = modalMusic(s.readOptionalSetup("printItem.xtx"))
	if catalog.Configured() {
		return true
	}
	s.warn("printItem.xtx has no usable catalogue")
	return false
}

// prepareShop 建立商店目录；结果缓存。
func (s *Session) prepareShop() bool {
	if !s.shopAvailable {
		return false
	}
	if s.shopCatalog != nil {
		return s.shopCatalog.Configured()
	}
	catalog, err := nnnruntime.NewShopCatalog(s.root, s.filenameEncoder)
	if err != nil {
		s.warn("shop.xtx: " + err.Error())
		s.shopAvailable = false
		return false
	}
	s.shopCatalog = catalog
	s.shopMusic = modalMusic(s.readOptionalSetup("shop.xtx"))
	if catalog.Configured() {
		return true
	}
	s.warn("shop.xtx has no usable catalogue")
	return false
}

// setInventoryPage 生成道具/商店页；选中行同时给出说明文本。
func (s *Session) setInventoryPage(request *ScriptModal, group, page, selected int) {
	if request == nil {
		return
	}
	read := s.modalVariables(nil)
	data := nnnruntime.ReferencePage{Group: group, Page: page}
	request.Text = nil
	add := func(id, flags int, label, asset, detail string, description []string) {
		if id+1 == selected {
			data.Selection = selected
			flags |= ModalRowSelected
			request.Text = append([]string(nil), description...)
		}
		data.Rows = append(data.Rows, nnnruntime.ReferenceRow{
			ID: id + 1, Flags: flags, Label: label, Asset: asset, Detail: detail,
		})
	}
	if request.Mode == nnnruntime.ModeShop {
		if s.shopCatalog == nil || s.shopVisit == nil {
			return
		}
		view := s.shopCatalog.Page(script.Value(group), script.Value(page), *s.shopVisit, read)
		request.Balance = int(view.Balance)
		data.Pages = max(1, int(view.PageCount))
		for _, row := range view.Rows {
			flags := ModalRowLocked
			if row.DetailSelectable {
				flags = ModalRowEnabled
			}
			if row.IsNew {
				flags |= ModalRowNew
			}
			if row.SoldOut {
				flags |= ModalRowSoldOut
			}
			if row.PurchaseEnabled {
				flags |= ModalRowPurchaseEnabled
			}
			detail := ""
			if row.HasPrice {
				detail = itoa(int(row.Price))
			}
			add(int(row.ID), flags, row.Name, row.Asset, detail, row.Description)
		}
	} else {
		if s.itemCatalog == nil {
			return
		}
		view := s.itemCatalog.Page(script.Value(group), script.Value(page), read)
		data.Pages = max(1, int(view.PageCount))
		for _, row := range view.Rows {
			flags := ModalRowLocked
			if row.DetailSelectable {
				flags = ModalRowEnabled
			}
			add(int(row.ID), flags, row.Name, row.Asset, itoa(int(row.Availability)), row.Description)
		}
	}
	setModalPage(request, data)
}

// actInventory 处理道具/商店的返回、分组、翻页、选中与购买。
func (s *Session) actInventory(request *ScriptModal, action ModalAction, value int) ModalResult {
	shop := request.Mode == nnnruntime.ModeShop
	if action == ModalBack {
		if request.Selection == 0 {
			s.dismissModal()
			return ModalExit
		}
		page := request.Page
		if shop {
			page = 0
		}
		s.setInventoryPage(request, request.Group, page, 0)
		request.Request = s.newModalRequest()
		return ModalUpdated
	}
	if action == ModalGroup {
		groups := 0
		if shop {
			if s.shopCatalog != nil {
				groups = s.shopCatalog.CategoryCount()
			}
		} else if s.itemCatalog != nil {
			groups = s.itemCatalog.CategoryCount()
		}
		if value < 0 || value >= groups {
			return ModalRejected
		}
		s.setInventoryPage(request, value, 0, 0)
		request.Request = s.newModalRequest()
		return ModalUpdated
	}
	if action == ModalPage && value >= 0 && value < request.Pages && value != request.Page &&
		(!shop || request.Selection == 0) {
		s.setInventoryPage(request, request.Group, value, 0)
		request.Request = s.newModalRequest()
		return ModalUpdated
	}
	if action == ModalChoose && value > 0 && request.Selection == 0 {
		enabled := false
		for _, row := range request.Rows {
			if row.ID == value && row.Flags&ModalRowEnabled != 0 {
				enabled = true
				break
			}
		}
		if enabled {
			if shop {
				if s.shopCatalog == nil {
					return ModalRejected
				}
				if seen, ok := s.shopCatalog.PlanSeen(script.Value(request.Group),
					script.Value(value-1), s.modalVariables(nil)); ok {
					if !s.commitModalWrites([]nnnruntime.InventoryVariableWrite{seen}) {
						return ModalRejected
					}
				}
			}
			s.setInventoryPage(request, request.Group, request.Page, value)
			request.Request = s.newModalRequest()
			return ModalUpdated
		}
	}
	if shop && action == ModalConfirm && value > 0 && value == request.Selection {
		if s.shopCatalog == nil {
			return ModalRejected
		}
		purchase, ok := s.shopCatalog.PlanPurchase(script.Value(request.Group),
			script.Value(value-1), s.modalVariables(nil))
		if !ok || !s.commitModalWrites(purchase.Writes) {
			s.setInventoryPage(request, request.Group, request.Page, value)
			return ModalUpdated
		}
		s.setInventoryPage(request, request.Group, 0, 0)
		request.Request = s.newModalRequest()
		return ModalUpdated
	}
	return ModalRejected
}
