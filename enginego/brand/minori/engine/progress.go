package engine

import (
	"sort"
	"time"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/state"
)

// ProgressStore 是 Minori 的全局进度表（原版 system.dat）。
//
// 脚本用 .setGlobal 写入的变量是跨周目的：通关标记、已读/解锁之外的全局开关、
// 标题画面判断都依赖它。它和槽位存档是两份数据：槽位保存“当前时间点”，
// system.dat 保存“整个账号的进度”。因此单独一个类型和独立的落盘时机。
type ProgressStore struct {
	storage state.StorageBackend
	key     string
	values  map[string]string
	dirty   bool
	// lastWrite 限制滑杆/脚本连续写时的磁盘次数；Save(force=true) 无视它。
	lastWrite time.Time
}

// NewProgressStore 建一个进度表；key 是 StorageBackend 里的文件名（如 system.dat）。
func NewProgressStore(storage state.StorageBackend, key string) *ProgressStore {
	return &ProgressStore{storage: storage, key: key, values: map[string]string{}}
}

// Load 读取并解码 system.dat；文件不存在时保持空表。
func (p *ProgressStore) Load() error {
	if p == nil || p.storage == nil {
		return nil
	}
	data, ok, err := p.storage.Read(p.key)
	if err != nil || !ok {
		return err
	}
	values, err := format.DecodeSystemDat(data)
	if err != nil {
		return err
	}
	p.values = values
	p.dirty = false
	return nil
}

// Values 返回当前进度表的副本。
func (p *ProgressStore) Values() map[string]string {
	out := make(map[string]string, len(p.values))
	for k, v := range p.values {
		out[k] = v
	}
	return out
}

// Get 返回一个进度值。
func (p *ProgressStore) Get(key string) string { return p.values[key] }

// Set 写入一个进度值；值没变时不标脏。
func (p *ProgressStore) Set(key, value string) {
	if p.values[key] == value {
		return
	}
	p.values[key] = value
	p.dirty = true
}

// Restore 用一份快照替换当前表（读档回滚或启动时灌入）。
func (p *ProgressStore) Restore(values map[string]string) {
	p.values = make(map[string]string, len(values))
	for k, v := range values {
		p.values[k] = v
	}
	p.dirty = true
}

// Merge 把其它来源的全局变量并进来（不覆盖已有键）。
func (p *ProgressStore) Merge(values map[string]string) {
	for k, v := range values {
		if _, exists := p.values[k]; !exists {
			p.values[k] = v
			p.dirty = true
		}
	}
}

// Dirty 报告是否有未落盘改动。
func (p *ProgressStore) Dirty() bool { return p.dirty }

// Save 落盘；非强制时最多每 5 秒写一次，与参考实现的检查点节奏一致。
func (p *ProgressStore) Save(force bool) error {
	if p == nil || p.storage == nil || !p.dirty {
		return nil
	}
	now := time.Now()
	if !force && now.Sub(p.lastWrite) < 5*time.Second {
		return nil
	}
	// 编码顺序固定：system.dat 是纯文本 TSV，map 随机序会让同一状态产生
	// 不同字节，备份/比对和“无改动不写盘”都失效。
	ordered := make(map[string]string, len(p.values))
	keys := make([]string, 0, len(p.values))
	for k := range p.values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ordered[k] = p.values[k]
	}
	data, err := format.EncodeSystemDat(ordered)
	if err != nil {
		return err
	}
	if err := p.storage.Write(p.key, data); err != nil {
		return err
	}
	p.dirty = false
	p.lastWrite = now
	return nil
}
