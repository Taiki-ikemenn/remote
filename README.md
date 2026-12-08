# remote - iPadでPCを操作する

iPadのSafari(ホーム画面に追加してアプリ風に)から、WindowsのPCを操作するツールです。
PC側は `iPadRemote.exe` を起動するだけ、iPad側は同じWi-Fiでアドレスを開くだけです。

## 使い方

1. `dist/iPadRemote-Windows.zip` をPCに展開し、`iPadRemote.exe` を起動する
   - 初回、Windowsが「ファイアウォールで許可しますか？」と聞くので **プライベートネットワーク** を許可
   - 初回だけ映像用の ffmpeg を自動でダウンロードします(数十MB)
2. 黒い画面に表示されたアドレス(例 `http://PC名.local:8765/`)をiPadのSafariで開く
3. PCのタップ → 4桁のPINを入力 → PC側の「許可しますか？」で「はい」(初回のみ)
4. 共有ボタン →「ホーム画面に追加」すると、次からワンタップで開けます

PCの管理画面は `http://127.0.0.1:8765/admin` (PC本体からのみ開けます)。PINの再発行、登録iPadの削除、画質、フタを閉じても止めない設定、自動起動などがあります。

## 機能

- 映像: H.264 (NVENC / QSV / AMF / x264 を自動選択)、最大120fps指定可、ビットレート最大120Mbps
- 音声: PCの音をiPadで再生、接続中はPC側スピーカーを消音(切断で元に戻す)
- 操作: タッチ(タップ=左クリック、長押し=右クリック、2本指=スクロール/拡大、3本指=画面切替)、Bluetoothマウス、物理キーボード、画面上キーボード(F1-F12, Ctrl/Alt/Win, ショートカット, 日本語入力用の文字入力バー)
- ファイル転送: 上部のフォルダボタンから、iPad→PC(PCの「ダウンロード/iPadRemote」に保存。保存先はPCのフォルダを開いて変更可)と、PCのフォルダを見てiPadへダウンロード。接続中のiPadだけが使えます
- ディスプレイ: メイン/拡張の切替、大きさ・位置の変更、「デフォルトに戻す」
- ノートPC: フタを閉じても止めない設定(電源オプションを変更。元に戻すボタンあり)
- 安全: 同じLAN内のみ。登録時はPIN+PC側の承認、以降は登録時に作った鍵による署名つき接続。映像・音声はDTLS-SRTPで暗号化

## 仮想ディスプレイ

ドライバは同梱していません。[Virtual Display Driver](https://github.com/VirtualDrivers/Virtual-Display-Driver) などを1回インストールすると、設定の「ディスプレイ」に「未接続」で出て、追加・大きさ変更ができます。

## 制限

- Windows実機での動作確認はまだ十分ではありません(開発環境はLinuxで、信号・認証・映像・音声・入力の通信は検証済み)
- 60fps超はSafari側の再生次第で、必ず出るとは限りません
- Ctrl+Alt+Del、UAC画面の操作はできません。iPadOS/Safariが奪うショートカットがあります
- 初回ペアリングはhttpのため、PINと承認ダイアログで守っています。信頼できるWi-Fiで使ってください

## ビルド

```
cd host
GOOS=windows GOARCH=amd64 go build -ldflags "-s -w" -o ../dist/iPadRemote.exe .
```
