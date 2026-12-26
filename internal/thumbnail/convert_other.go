//go:build !darwin

package thumbnail

import "context"

// convert leaves the format to the page, which reads what its web view does.
func convert(context.Context, string) ([]byte, error) {
	return nil, errOriginal
}

func convertSize(context.Context, string, int) ([]byte, error) {
	return nil, errOriginal
}
