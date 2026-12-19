package pan115

import (
	"context"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
)

// UploadProgress describes the object body only. Hashing, callbacks and local
// reads for rapid-upload challenges do not generate these events.
type UploadProgress struct {
	Bytes, Total int64
	Multipart    bool
}

type progressKey struct{}

// WithUploadProgress scopes the listener to one upload, including its part retries.
func WithUploadProgress(ctx context.Context, report func(UploadProgress)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}

type partListener struct {
	report        func(UploadProgress)
	offset, total int64
	multipart     bool
}

func progressOption(ctx context.Context, offset, total int64, multipart bool) oss.Option {
	report, _ := ctx.Value(progressKey{}).(func(UploadProgress))
	return oss.Progress(partListener{report, offset, total, multipart})
}

func (l partListener) ProgressChanged(e *oss.ProgressEvent) {
	if l.report == nil || (e.EventType != oss.TransferDataEvent && e.EventType != oss.TransferStartedEvent) {
		return
	}
	// ConsumedBytes starts over for each PUT. An attempted part contributes
	// only its current offset, even if the same bytes are sent again.
	l.report(UploadProgress{Bytes: min(l.offset+e.ConsumedBytes, l.total), Total: l.total, Multipart: l.multipart})
}
