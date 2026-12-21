# Media Explorer for Android: versions

The newest is at the top. `scripts/release-app.ps1` uses a version's section as its release notes.

## 1.2.0

- A new look: graphite and champagne gold, a new icon, and a player with clearer buttons and a lighter bar over the picture.
- Held upright, the player shows the file name above its buttons.
- The player opens, closes and shows its buttons with short, soft movements. "Remove animations" in Android settings is followed.

## 1.1.1

- Videos no longer play with sound but a black or wrong picture. What this phone's decoder can't fully handle, such as 10-bit video, is now converted by the server.
- Every video starts full screen and horizontal. Only the new Rotate button makes it vertical; turning the phone does not.
- A button at the top of the player switches its words between English and traditional Chinese.

## 1.1.0

Videos play in the app's own player, straight from the original file.

- Jumping in MKV files no longer waits for the server to convert them again.
- The picture follows your finger while you swipe to another time, and what was already loaded stays on the phone, so going back is quick.
- The next video is loaded before the current one ends.
- Files this phone can't play by itself, such as some with DTS sound, still play the old way.
- MX Player is still there, under "More" in the player. If "Open videos in MX Player Pro" is on in Settings, turn it off to use the new player.

## 1.0.0

The first version. Needs Android 8 or later and a Media Explorer server.

- Shows your server's library, and remembers its address.
- Opens videos in MX Player Pro where you stopped, and saves your place to the server when you leave it.
- Keeps playing with the screen off, with controls in the notification and on the lock screen.
- Swipes for seeking, volume and brightness; double-tap to skip, hold for 2×, pinch to zoom, and a screen lock.

To install, download `MediaExplorer-1.0.0.apk` on your phone, open it, and allow installing from that app if Android asks.
