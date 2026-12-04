package rootedfile

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/filemanager"
)

// Root keeps Taildrop operations confined to the opened receive directory.
type Root struct {
	*os.Root
	owner *defaultManager
}

type defaultManager struct {
	filemanager.Manager
	uid, gid int
}

func WithDefault(ctx context.Context, base, temp string, uid, gid int) context.Context {
	ctx = filemanager.WithDefault(ctx, base, temp, uid, gid)
	manager := service.FromContext[filemanager.Manager](ctx)
	return service.ContextWith[filemanager.Manager](ctx, &defaultManager{manager, uid, gid})
}

func OpenRoot(ctx context.Context, name string) (*Root, error) {
	manager := service.FromContext[filemanager.Manager](ctx)
	if manager != nil {
		opener, ok := manager.(interface{ OpenRoot(string) (*Root, error) })
		if !ok {
			return nil, fmt.Errorf("file manager %T does not support rooted access", manager)
		}
		return opener.OpenRoot(name)
	}
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return &Root{Root: root}, nil
}

func (m *defaultManager) OpenRoot(name string) (*Root, error) {
	root, err := os.OpenRoot(m.BasePath(name))
	if err != nil {
		return nil, err
	}
	return &Root{Root: root, owner: m}, nil
}

func (r *Root) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	if r.owner == nil || (r.owner.uid == os.Getuid() && r.owner.gid == os.Getgid()) || flag&os.O_CREATE == 0 {
		return r.Root.OpenFile(name, flag, perm)
	}
	// Only set ownership on a file this call created, through its open descriptor.
	file, err := r.Root.OpenFile(name, flag|os.O_EXCL, perm)
	if errors.Is(err, os.ErrExist) && flag&os.O_EXCL == 0 {
		return r.Root.OpenFile(name, flag&^os.O_CREATE, perm)
	}
	if err != nil {
		return nil, err
	}
	if err = file.Chown(r.owner.uid, r.owner.gid); err != nil {
		file.Close()
		_ = r.Root.Remove(name)
		return nil, err
	}
	return file, nil
}
