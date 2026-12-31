package classic

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// LINK 的 CG 排列、回想插图和场景标签是三张独立表。回想行的
// WORD 索引指向标签表，与 params.dat 的脚本下标没有数值对应关系。
type LinkAlbumItem struct {
	ID int
	Thumb, Label string
}

type LinkAlbumData struct {
	CG, Scenes [][]LinkAlbumItem
	Pages []LinkPage
}

type LinkPage struct {
	Title string
	ID, W, H int
	Controls []LinkControl
}

type LinkControl struct {
	ID, X, Y, W, H, Class int
	Style uint32
	Name, Label string
}

func linkPages(b []byte, p program, ids []int) []LinkPage {
	data := resourceBlobs(b,p,5,ids)
	var out []LinkPage
	for _, id := range ids {
		d,ok := parseDialog(data[id])
		if !ok || d.title=="" || d.w<=0 || d.h<=0 { continue }
		t := LinkPage{Title:d.title,ID:id,W:d.w,H:d.h}
		for _,c:=range d.controls {
			t.Controls=append(t.Controls,LinkControl{c.id,c.x,c.y,c.w,c.h,c.class,c.style,c.name,c.label})
		}
		out=append(out,t)
	}
	return out
}

func (p program) albumRows(table, labels uint32, tabs, stride, limit int) [][]LinkAlbumItem {
	ptrs:=p.at(table)
	if len(ptrs)<tabs*4 { return nil }
	out:=make([][]LinkAlbumItem,tabs)
	for j:=range out {
		rows:=p.at(le.Uint32(ptrs[j*4:]))
		for n:=0; ;n++ {
			if n>64 || len(rows)<stride { return nil }
			id:=word(rows)
			if id==65535 { break }
			if id>=limit { return nil }
			item:=LinkAlbumItem{ID:id}
			if stride==8 {
				item.Thumb=strings.TrimSuffix(p.name(le.Uint32(rows[4:])), ".vrm")
				if !strings.HasPrefix(item.Thumb,"cg") { return nil }
				if labels!=0 {
					item.Label=p.name(labels+uint32(id)*4)
					if item.Label=="" { return nil }
				}
			}
			out[j]=append(out[j],item)
			rows=rows[stride:]
		}
		if len(out[j])==0 { return nil }
	}
	return out
}

// ReadLinkSceneLabels 返回 PE 标签表按 label id 排列的场景名。
// secret.ini 的 scene 字节顺序是 label id 顺序，而 params.SceneEntries 是脚本顺序，
// 两者在部分作品（如 19）并不相同。
func ReadLinkSceneLabels(root, first string, labelsVA uint32, count int) []string {
	if labelsVA == 0 || count <= 0 {
		return nil
	}
	files, _ := os.ReadDir(root)
	for _, f := range files {
		if !strings.EqualFold(filepath.Ext(f.Name()), ".exe") {
			continue
		}
		st, err := os.Stat(filepath.Join(root, f.Name()))
		if err != nil || !st.Mode().IsRegular() || st.Size() > 16<<20 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, f.Name()))
		if err != nil {
			continue
		}
		p := sections(b)
		out := make([]string, count)
		ok := true
		for i := range out {
			name := plainString(p, labelsVA+uint32(4*i))
			if name == "" {
				ok = false
				break
			}
			out[i] = name
		}
		if ok {
			return out
		}
	}
	return nil
}

func plainString(p program, addr uint32) string {
	raw := p.at(addr)
	if len(raw) < 4 {
		return ""
	}
	pb := p.at(le.Uint32(raw))
	if len(pb) == 0 {
		return ""
	}
	n := bytes.IndexByte(pb[:min(260, len(pb))], 0)
	if n <= 0 {
		return ""
	}
	return strings.ToLower(plain(pb[:n]))
}



// 只读取已确认版本的数据区。安装器、不同地区再版或截断的表不能
// 通过总数及名称校验时，保留当前目录，避免将错误的场景交给 VM。
func ReadLinkAlbum(root, first string, groups, scenes int) *LinkAlbumData {
	type addresses struct { cg, replay, labels uint32; tabs int }
	a,ok:=map[string]addresses{
		"あすか":{0x4fc590,0x4fc708,0x4fe8f8,4},
		"美咲":{0x4d9188,0x4d9350,0x4d7060,4},
		"吉乃川":{0x4db2e8,0x4db4c0,0x4d9118,4},
		"さくら":{0x4e3b78,0x4e3b8c,0x4e1930,5},
		"綾華":{0x4eebe8,0x4eed90,0x4eca80,4},
	}[first]
	if !ok { return nil }
	files,_:=os.ReadDir(root)
	for _,f:=range files {
		if !strings.EqualFold(filepath.Ext(f.Name()),".exe") { continue }
		st,err:=os.Stat(filepath.Join(root,f.Name()))
		if err!=nil || !st.Mode().IsRegular() || st.Size()>16<<20 { continue }
		b,err:=os.ReadFile(filepath.Join(root,f.Name()))
		if err!=nil { continue }
		p:=sections(b)
		cg:=p.albumRows(a.cg,0,a.tabs,16,groups)
		sc:=p.albumRows(a.replay,a.labels,a.tabs,8,scenes)
		if cg==nil || sc==nil { continue }
		ids:=[]int{102,104,105,106,107,108}
		if first=="あすか" { ids=[]int{212,210,216,211,217} }
		return &LinkAlbumData{cg,sc,linkPages(b,p,ids)}
	}
	return nil
}
