package metadata

import "testing"

func TestChineseTitleText(t *testing.T) {
	in := "【繁體中文版】【NTR・女同對決】那孩子的純愛女友小×，終究贏不過我的地雷系出軌小×♡【KU100】"
	got := editionRe.ReplaceAllString(in, "")
	if got != "【NTR・女同對決】那孩子的純愛女友小×，終究贏不過我的地雷系出軌小×♡【KU100】" || !isChinese(got) {
		t.Fatal(got)
	}
	if isChinese("【NTR・レズバトル】あの子の純愛彼女マ×コは、私の地雷系浮気マ×コには勝てませんでした♡【KU100】") {
		t.Fatal("japanese")
	}
}
