package volumes

import "strings"

// UploadPrefix starts the name of a file that is still being uploaded.
const UploadPrefix = ".me-upload-"

// IsUpload reports whether name is such a file. It is never indexed, whatever
// ShowHidden says.
func IsUpload(name string) bool { return strings.HasPrefix(name, UploadPrefix) }
