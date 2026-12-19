// The player's own words in English or traditional Chinese. English is the key, so a word without
// a translation (a message from the server, say) is shown as it is. Titles are not touched here:
// translate.svelte.ts does names.

export type Lang = 'en' | 'zh'
const KEY = 'me.playerLang'

export const ZH: Record<string, string> = {
  // the bar
  'Playback controls': '播放控制',
  'Nothing playing': '沒有播放中的項目',
  'Open a video or a song to start': '開啟影片或歌曲即可播放',
  'Hide player': '隱藏播放器',
  'Show player': '顯示播放器',
  'Previous': '上一個',
  'Back 10 seconds': '倒退 10 秒',
  'Play': '播放',
  'Pause': '暫停',
  'Play/Pause': '播放／暫停',
  'Forward 10 seconds': '快轉 10 秒',
  'Next': '下一個',
  'Seek': '播放位置',
  'Quality': '畫質',
  'Quality (lower uses less bandwidth; converted on the server)': '畫質（較低較省流量，由伺服器轉檔）',
  'Original': '原始',
  'How the server is sending this file': '伺服器傳送此檔案的方式',
  'Direct': '直接播放',
  'Remux': '重新封裝',
  'Converting audio': '轉換音訊',
  'Transcoding': '轉檔',
  'Lyrics': '歌詞',
  'Lyrics off': '關閉歌詞',
  'Subtitles': '字幕',
  'Subtitles off': '關閉字幕',
  'Playback speed': '播放速度',
  'Mute': '靜音',
  'Unmute': '取消靜音',
  'Volume': '音量',
  'Play in background': '背景播放',
  'Play in background: on (keeps playing when the screen is locked or the player is closed)': '背景播放：開（鎖定螢幕或關閉播放器後仍繼續播放）',
  'Play in background: off': '背景播放：關',
  'Fullscreen': '全螢幕',
  'Exit fullscreen': '離開全螢幕',
  'Stop': '停止',
  'Stop and close': '停止並關閉',
  // More
  'More player options': '更多播放選項',
  'More: repeat, sleep timer, timing': '更多：重複播放、睡眠計時器、字幕時間',
  'Your rating': '你的評分',
  'none': '未評分',
  'Remove the rating': '移除評分',
  'Queue': '播放佇列',
  'Shuffle': '隨機播放',
  'Add to playlist…': '加入播放清單…',
  'Repeat': '重複播放',
  'Off': '關',
  'All': '全部',
  'This one': '單一項目',
  'Sleep timer': '睡眠計時器',
  'left': '後停止',
  'after this file': '播完此檔案後',
  'After this file': '播完此檔案後',
  'Turn off': '關閉',
  'min': '分鐘',
  'Speed': '速度',
  'Lyrics timing': '歌詞時間',
  'Subtitle timing': '字幕時間',
  'Half a second sooner': '提早半秒',
  'Half a second later': '延後半秒',
  'Reset': '重設',
  's': '秒',
  'Louder than 100%': '音量超過 100%',
  // the stage
  'Player': '播放器',
  'Back to folder': '返回資料夾',
  'Back': '返回',
  'How the picture fills the screen': '畫面填滿螢幕的方式',
  'Fit': '適合',
  'Crop': '裁切',
  'Stretch': '拉伸',
  'Turn the picture': '旋轉畫面',
  'Rotate': '旋轉',
  'Continue in MX Player Pro': '在 MX Player Pro 繼續播放',
  'Unlock': '解鎖',
  'Lock the screen': '鎖定螢幕',
  'Loading': '載入中',
  'Mark as watched': '標記為已觀看',
  'Mark as not watched': '標記為未觀看',
  'Watched. Mark as not watched': '已觀看。標記為未觀看',
  'Add to favourites': '加入最愛',
  'Remove from favourites': '從最愛移除',
  'Favourite. Remove from favourites': '已加入最愛。從最愛移除',
  'Play here': '在這裡播放',
  'Try MX again': '再試一次 MX',
  "Can't play this here yet": '暫時無法在這裡播放',
  'Download file': '下載檔案',
  // messages
  'The video stopped before the end. Press play or seek to continue from here.': '影片提早停止。按播放或拖動進度即可從這裡繼續。',
  'The video stopped. Another video may be converting on the server; try again in a moment, or seek to a new spot.': '影片已停止。伺服器可能正在轉換另一部影片，請稍後再試，或跳到其他位置。',
  'This file could not be played.': '無法播放此檔案。',
  "This device can't show this video's picture, and converting is turned off on the server.": '此裝置無法顯示這部影片的畫面，而伺服器已關閉轉檔。',
  'Could not start playback.': '無法開始播放。',
  "This file can't be played in the browser.": '瀏覽器無法播放此檔案。',
  'this video needs transcoding, which is turned off on this server (ME_TRANSCODE_LIMIT=0)': '這部影片需要轉檔，但伺服器已關閉轉檔（ME_TRANSCODE_LIMIT=0）',
  'Playing in the phone\u2019s player.': '正在手機的播放器中播放。',
  'Playing in MX Player. Your place is saved here when you leave it.': '正在 MX Player 中播放。離開時會在這裡儲存播放位置。',
  'Could not open MX Player.': '無法開啟 MX Player。',
  'busy, try again shortly': '伺服器忙碌中，請稍後再試',
  'another subtitle track is being read, try again shortly': '正在讀取另一條字幕，請稍後再試',
  'this subtitle file could not be read': '無法讀取此字幕檔',
  'this subtitle track could not be read': '無法讀取此字幕軌',
  'MX Player could not play this file.': 'MX Player 無法播放此檔案。',
  'MX Player is not installed on this phone.': '這部手機沒有安裝 MX Player。',
}

class PlayerText {
  lang = $state<Lang>('en')
  constructor() {
    try { if (localStorage.getItem(KEY) === 'zh') this.lang = 'zh' } catch { /* private mode */ }
  }
  set(l: Lang) {
    this.lang = l
    try { localStorage.setItem(KEY, l) } catch { /* private mode */ }
  }
  toggle() { this.set(this.lang === 'zh' ? 'en' : 'zh') }
}
export const playerText = new PlayerText()

// say is an English word of the player as shown now.
export function say(en: string): string {
  return playerText.lang === 'zh' ? ZH[en] ?? en : en
}

// sayTrack is a subtitle track's label: the language and title stay, what the server adds is turned.
export function sayTrack(label: string): string {
  if (playerText.lang !== 'zh') return label
  return label.replace(/ \(embedded\)$/, '（內嵌）').replace(/ · forced(?=（|$)/, ' · 強制').replace(/^Track (\d+)/, '字幕 $1')
}
