package idle

import "time"

// Quiet is how long nobody has used the app: since the last use, or since the
// start. A nil Gate is always long quiet.
func (g *Gate) Quiet() time.Duration {
	if g == nil {
		return time.Duration(1<<63 - 1)
	}
	return time.Since(g.start) - time.Duration(g.last.Load())
}
