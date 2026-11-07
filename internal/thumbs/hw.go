package thumbs

import (
	"context"
	"strings"

	"github.com/davidho/media-explorer/internal/execx"
)

const vaapiDevice = "/dev/dri/renderD128"

// DetectVAAPI reports whether the VAAPI render device can decode video.
func DetectVAAPI(ctx context.Context, r execx.Runner) bool {
	out, err := r.Run(ctx, "vainfo", "--display", "drm", "--device", vaapiDevice)
	return err == nil && strings.Contains(string(out), "VAEntrypointVLD")
}
