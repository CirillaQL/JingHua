package main

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/plugins/permissionflow"
)

// DiskAccess is whether the app has Full Disk Access, which lets it read
// the folders macOS protects (Desktop, Documents, Downloads, removable and
// network volumes, other apps' data) without asking for each.
type DiskAccess struct {
	// Status is "granted", "denied", "unknown" (the system can't tell) or
	// "unsupported" (the system keeps no such permission, as Windows and
	// Linux).
	Status string `json:"status"`
	// Title is the permission's name as the system's settings show it.
	Title string `json:"title"`
}

// Permissions checks and asks for the system permissions the app uses, with
// plugins/permissionflow.
type Permissions struct{}

// DiskAccess reports whether the app has Full Disk Access, without asking.
func (Permissions) DiskAccess() DiskAccess {
	return diskAccess()
}

// GuideDiskAccess opens System Settings at Full Disk Access, with a panel
// under its window holding the app to drag into the list, and waits until
// the user gives it, closes the panel or System Settings, or ten minutes
// pass. It returns the status then.
func (Permissions) GuideDiskAccess(ctx context.Context) (DiskAccess, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	_, err := permissionflow.Guide(ctx, permissionflow.FullDiskAccess, permissionflow.GuideOptions{})
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		return DiskAccess{}, err
	}
	return diskAccess(), nil
}

func diskAccess() DiskAccess {
	p := permissionflow.FullDiskAccess
	d := DiskAccess{Title: p.Title()}
	st, err := permissionflow.Check(p)
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		d.Status = "unsupported"
	case err != nil:
		d.Status = "unknown"
	default:
		switch st {
		case permissionflow.Granted:
			d.Status = "granted"
		case permissionflow.Denied, permissionflow.NotDetermined:
			d.Status = "denied"
		default:
			d.Status = "unknown"
		}
	}
	return d
}
