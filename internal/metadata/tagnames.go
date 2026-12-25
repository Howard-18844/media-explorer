package metadata

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"slices"
	"strings"
	"time"
)

// ---- the traditional Chinese names of tags ----
//
// A work keeps the Japanese and English names of its tags. The Chinese ones
// are asked of DLsite apart from that, once for each tag and not for each work.

// tagLang is how DLsite's own names are kept among the translations.
const tagLang = "zh-Hant-tag"

// tagsZh are names of common tags, for until DLsite was asked and for JAV:
// "Japanese=Chinese" on each line.
//
//go:embed tags_zh.txt
var tagsZh string

var knownTags = func() map[string]string {
	m := map[string]string{}
	for line := range strings.Lines(tagsZh) {
		if ja, zh, ok := strings.Cut(strings.TrimSpace(line), "="); ok && ja[0] != '#' {
			m[ja] = zh
		}
	}
	return m
}()

// TagName is a tag in the three languages; one that is not known is "".
type TagName struct {
	Name string `json:"name"` // as works show it: the Japanese one
	En   string `json:"en,omitempty"`
	Zh   string `json:"zh,omitempty"`
}

// japanese is what the shapes of characters that only Japanese has are in
// traditional Chinese; a name of nothing but such characters needs no more.
var japanese = strings.NewReplacer("悪", "惡", "圧", "壓", "囲", "圍", "医", "醫", "為", "為", "栄", "榮", "駅", "驛", "円", "圓", "応", "應", "桜", "櫻",
	"仮", "假", "価", "價", "画", "畫", "会", "會", "絵", "繪", "学", "學", "楽", "樂", "巻", "卷", "関", "關", "観", "觀", "顔", "顏", "気", "氣", "帰", "歸",
	"旧", "舊", "強", "強", "郷", "鄉", "暁", "曉", "経", "經", "軽", "輕", "県", "縣", "剣", "劍", "権", "權", "験", "驗", "獣", "獸", "広", "廣", "黒", "黑",
	"国", "國", "済", "濟", "雑", "雜", "残", "殘", "糸", "絲", "歯", "齒", "児", "兒", "辞", "辭", "実", "實", "写", "寫", "釈", "釋", "収", "收", "従", "從",
	"縦", "縱", "処", "處", "緒", "緒", "焼", "燒", "奨", "獎", "乗", "乘", "浄", "淨", "縄", "繩", "触", "觸", "嬢", "孃", "寝", "寢", "尽", "盡", "図", "圖", "粋", "粹",
	"酔", "醉", "声", "聲", "静", "靜", "摂", "攝", "専", "專", "戦", "戰", "浅", "淺", "双", "雙", "捜", "搜", "総", "總", "騒", "騷", "蔵", "藏", "続", "續",
	"堕", "墮", "対", "對", "体", "體", "沢", "澤", "単", "單", "団", "團", "弾", "彈", "昼", "晝", "鋳", "鑄", "聴", "聽", "転", "轉", "伝", "傳", "点", "點",
	"灯", "燈", "闘", "鬥", "徳", "德", "独", "獨", "読", "讀", "弐", "貳", "脳", "腦", "悩", "惱", "売", "賣", "発", "發", "髪", "髮", "抜", "拔", "蛮", "蠻",
	"辺", "邊", "変", "變", "宝", "寶", "豊", "豐", "没", "沒", "満", "滿", "黙", "默", "薬", "藥", "訳", "譯", "与", "與", "様", "樣", "謡", "謠", "来", "來",
	"頼", "賴", "乱", "亂", "覧", "覽", "竜", "龍", "隷", "隸", "芸", "藝", "断", "斷", "挿", "插", "数", "數", "効", "效", "覚", "覺", "隠", "隱", "髄", "髓", "姦", "姦", "艶", "艷", "壊", "壞", "懐", "懷", "両", "兩", "緑", "綠", "涙", "淚", "塁", "壘", "霊", "靈", "恋", "戀", "錬", "鍊", "労", "勞", "楼", "樓",
	"湾", "灣", "拡", "擴", "検", "檢", "妊", "妊", "姉", "姊", "撮", "撮", "歓", "歡", "説", "說", "録", "錄", "窓", "窗", "鉄", "鐵", "倶", "俱")

func hasKana(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 'ぁ' && r <= 'ゖ' || r >= 'ァ' && r <= 'ヺ' || r == 'ー' })
}
func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x3400 && r <= 0x9FFF })
}

// TagNames lists the tags of all works that db shows. DLsite's own Chinese
// name counts first, then the known ones, then what a service translated.
func TagNames(ctx context.Context, db, whole *sql.DB) ([]TagName, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT name, alt FROM work_terms WHERE kind='tag'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TagName{}
	at := map[string]int{}
	for rows.Next() {
		var name, alt string
		if err := rows.Scan(&name, &alt); err != nil {
			return nil, err
		}
		t := TagName{Name: name}
		if alt != "" {
			t = TagName{Name: alt, En: name}
		}
		if i, ok := at[t.Name]; ok {
			if out[i].En == "" {
				out[i].En = t.En
			}
			continue
		}
		at[t.Name] = len(out)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	kept := map[string]map[string]string{tagLang: {}, "zh-Hant": {}}
	trs, err := whole.QueryContext(ctx, `SELECT source, lang, text FROM translations WHERE lang IN (?, 'zh-Hant') AND text<>''`, tagLang)
	if err != nil {
		return nil, err
	}
	defer trs.Close()
	for trs.Next() {
		var source, lang, text string
		if err := trs.Scan(&source, &lang, &text); err != nil {
			return nil, err
		}
		kept[lang][source] = text
	}
	for i := range out {
		n := out[i].Name
		zh := kept[tagLang][n]
		if zh == "" {
			zh = knownTags[n]
		}
		if zh == "" {
			zh = kept["zh-Hant"][n]
		}
		if zh == "" && hasHan(n) && !hasKana(n) {
			zh = japanese.Replace(n)
		}
		out[i].Zh = zh
	}
	return out, trs.Err()
}

// tagPass asks DLsite for the Chinese names of tags that have none yet, by way
// of works that have them: those with the most such tags first.
func (s *Service) tagPass(ctx context.Context) error {
	var refused []string // works it would not tell about, in a row
	for {
		if err := s.Idle.Wait(ctx); err != nil {
			return err
		}
		code, want, err := s.tagWork(ctx)
		if err != nil || code == "" {
			return err
		}
		names := map[string]string{} // Japanese -> Chinese
		ja, err := s.C.dlProduct(ctx, code, "")
		if err == nil {
			var zh dlProduct
			if zh, err = s.C.dlProduct(ctx, code, "zh_TW"); err == nil {
				byID := map[string]string{}
				for _, g := range zh.Genres {
					byID[string(g.ID)] = strings.TrimSpace(g.Name)
				}
				for _, g := range ja.Genres {
					if n := byID[string(g.ID)]; n != "" && !hasKana(n) && (hasHan(n) || n != g.Name) {
						names[g.Name] = n
					}
				}
			}
		}
		if s.tagless == nil {
			s.tagless = map[string]bool{}
		}
		if errors.Is(err, ErrRefused) && ctx.Err() == nil {
			// One work it chokes on does not keep the others waiting.
			s.tagless[code] = true
			if refused = append(refused, code); len(refused) < maxFails {
				continue
			}
			for _, c := range refused { // it refuses everything: these again later
				delete(s.tagless, c)
			}
			return err
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		refused = nil
		s.tagless[code] = true // asked: whatever it did not say, another work may
		now := time.Now().UnixMilli()
		for n, zh := range names {
			if _, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO translations(source, lang, text, at) VALUES(?,?,?,?)`, n, tagLang, zh, now); err != nil {
				return err
			}
		}
		if ja.Workno == "" {
			continue // no longer sold
		}
		for _, n := range want { // of what the shop has no name for in Chinese
			if names[n] == "" {
				if _, err := s.DB.ExecContext(ctx, `INSERT INTO translations(source, lang, text, at) VALUES(?,?,'',?)
					ON CONFLICT(source, lang) DO UPDATE SET at=excluded.at WHERE text=''`, n, tagLang, now); err != nil {
					return err
				}
			}
		}
	}
}

// tagWork is the DLsite work with the most tags whose Chinese name was not
// asked for yet, and those tags; "" when there is none.
func (s *Service) tagWork(ctx context.Context) (string, []string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT w.code, CASE t.alt WHEN '' THEN t.name ELSE t.alt END AS ja FROM works w
		JOIN work_terms t ON t.root=w.root AND t.rel=w.rel AND t.kind='tag'
		WHERE w.state='ok' AND w.source='dlsite' AND w.code<>''
		AND NOT EXISTS(SELECT 1 FROM translations x WHERE x.source=(CASE t.alt WHEN '' THEN t.name ELSE t.alt END) AND x.lang=? AND (x.text<>'' OR x.at>?))`,
		tagLang, time.Now().Add(-retryNone).UnixMilli())
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	of := map[string][]string{}
	for rows.Next() {
		var code, ja string
		if err := rows.Scan(&code, &ja); err != nil {
			return "", nil, err
		}
		if !s.tagless[code] {
			of[code] = append(of[code], ja)
		}
	}
	best := ""
	for code, l := range of {
		if best == "" || len(l) > len(of[best]) || len(l) == len(of[best]) && code < best {
			best = code
		}
	}
	slices.Sort(of[best])
	return best, of[best], rows.Err()
}
