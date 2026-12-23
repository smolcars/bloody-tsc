package os

import (
	"internal/filepathlite"
	"io"
	"io/fs"
	"syscall"
	"time"
)

//blood:rt.native.file_stat
func fileInfo(path string, follow bool, out *[8]int64) int

//blood:rt.native.fd_stat
func fdInfo(fd int, out *[8]int64) int

type fileStat struct {
	name    string
	size    int64
	mode    FileMode
	modTime time.Time
	dev     int64
	inode   int64
	path    string // on Windows, to find the last two later
}

func (fs *fileStat) Size() int64        { return fs.size }
func (fs *fileStat) Mode() FileMode     { return fs.mode }
func (fs *fileStat) ModTime() time.Time { return fs.modTime }

// Sys is empty: Go's result depends on the system.
func (fs *fileStat) Sys() any { return nil }

func statNolog(name string) (FileInfo, error) { return stat("stat", name, true) }

func lstatNolog(name string) (FileInfo, error) {
	return stat("lstat", name, windows && name != "" && IsPathSeparator(name[len(name)-1]))
}

func stat(op, name string, follow bool) (FileInfo, error) {
	var out [8]int64
	if e := fileInfo(name, follow, &out); e < 0 {
		if windows {
			switch {
			case name == "":
				op = map[string]string{"stat": "Stat", "lstat": "Lstat"}[op]
			case out[7] == 1:
				op = "CreateFile"
			default:
				op = "GetFileAttributesEx"
			}
		}
		return nil, pathError(op, name, e)
	}
	return newStat(name, &out), nil
}

func (f *File) Stat() (FileInfo, error) {
	if f == nil {
		return nil, ErrInvalid
	}
	fd, err := f.begin()
	if err != nil {
		return nil, f.wrapErr("stat", err)
	}
	defer f.end()
	var out [8]int64
	if e := fdInfo(fd, &out); e < 0 {
		return nil, pathError("stat", f.name, e)
	}
	return newStat(f.name, &out), nil
}

func newStat(name string, out *[8]int64) *fileStat {
	s := &fileStat{name: filepathlite.Base(name), size: out[1], modTime: time.Unix(out[2], out[3]), dev: out[4], inode: out[5]}
	if windows {
		s.mode = windowsMode(uint32(out[0]), uint32(out[6]), out[7])
		s.path = name
	} else {
		s.mode = unixMode(uint32(out[0]))
	}
	return s
}

func unixMode(m uint32) FileMode {
	mode := FileMode(m & 0777)
	switch m & syscall.S_IFMT {
	case syscall.S_IFBLK:
		mode |= ModeDevice
	case syscall.S_IFCHR:
		mode |= ModeDevice | ModeCharDevice
	case syscall.S_IFDIR:
		mode |= ModeDir
	case syscall.S_IFIFO:
		mode |= ModeNamedPipe
	case syscall.S_IFLNK:
		mode |= ModeSymlink
	case syscall.S_IFSOCK:
		mode |= ModeSocket
	}
	if m&syscall.S_ISGID != 0 {
		mode |= ModeSetgid
	}
	if m&syscall.S_ISUID != 0 {
		mode |= ModeSetuid
	}
	if m&syscall.S_ISVTX != 0 {
		mode |= ModeSticky
	}
	return mode
}

// windowsMode is Go's rule for the attributes, the tag of a reparse point (a link, or something else)
// and the type of an open file: 2 is a console or another device, 3 a pipe.
func windowsMode(attributes, tag uint32, kind int64) (m FileMode) {
	const (
		readOnly     = 1
		directory    = 0x10
		reparsePoint = 0x400
		surrogate    = 0x20000000 // the tag says that it stands for another file
	)
	m = 0666
	if attributes&readOnly != 0 {
		m = 0444
	}
	if attributes&reparsePoint == 0 || tag&surrogate == 0 {
		if attributes&directory != 0 {
			m |= ModeDir | 0111
		}
		switch kind {
		case 3:
			m |= ModeNamedPipe
		case 2:
			m |= ModeDevice | ModeCharDevice
		}
	}
	if attributes&reparsePoint != 0 {
		switch tag {
		case 0xa000000c: // a symbolic link
			m |= ModeSymlink
		case 0x80000023:
			m |= ModeSocket
		case 0x80000013: // a deduplicated file
		default: // for example a junction
			m |= ModeIrregular
		}
	}
	return
}

func sameFile(a, b *fileStat) bool {
	return a.identify() && b.identify() && a.dev == b.dev && a.inode == b.inode
}

// identify asks for the numbers of the file, which Windows does not say without opening it.
func (s *fileStat) identify() bool {
	if !windows || s.inode != 0 {
		return true
	}
	fd := fileOpen(s.path, O_RDONLY, 0)
	if fd < 0 {
		return false
	}
	var out [8]int64
	e := fdInfo(fd, &out)
	fileClose(fd)
	s.dev, s.inode = out[4], out[5]
	return e >= 0
}

type dirInfo struct {
	names []string
	kinds []uint64
}

// openDirNolog reads the directory at once.
func openDirNolog(name string) (*File, error) {
	f := newFile(noFile, name, false)
	if e := f.list(-1); e < 0 {
		return nil, pathError("open", name, e)
	}
	return f, nil
}

// list reads the names of the directory fd, or of the one with this name if fd is negative.
func (f *File) list(fd int) int {
	e := 0
	d := &dirInfo{}
	if fd >= 0 {
		d.names = fdList(fd, &d.kinds, &e)
	} else {
		d.names = fileList(f.name, &d.kinds, &e)
	}
	if e >= 0 {
		f.dirinfo.Store(d)
	}
	return e
}

func (f *File) readdir(n int, mode readdirMode) (names []string, dirents []DirEntry, infos []FileInfo, err error) {
	f.listing.Lock()
	defer f.listing.Unlock()
	d := f.dirinfo.Load()
	if f.sysfd.Load() == closed {
		d = nil
	}
	if d == nil {
		fd, err := f.begin()
		if err != nil {
			return nil, nil, nil, &PathError{Op: "readdirent", Path: f.name, Err: err} // not wrapped, as in Go
		}
		defer f.end()
		if e := f.list(fd); e < 0 {
			return nil, nil, nil, pathError("readdirent", f.name, e)
		}
		d = f.dirinfo.Load()
	}
	for i, name := range d.names {
		if n > 0 && len(names)+len(dirents)+len(infos) == n {
			d.names, d.kinds = d.names[i:], d.kinds[i:]
			return
		}
		if mode == readdirName {
			names = append(names, name)
			continue
		}
		entry := &dirEntry{parent: f.name, name: name}
		if windows {
			entry.typ = windowsMode(uint32(d.kinds[i]), uint32(d.kinds[i]>>32), 0).Type()
		} else {
			entry.typ = unixMode(uint32(d.kinds[i]) << 12).Type()
		}
		if mode == readdirFileInfo || d.kinds[i] == 0 && !windows {
			info, err := lstatNolog(entry.path())
			if IsNotExist(err) {
				continue // deleted since then
			}
			if err != nil {
				d.names, d.kinds = d.names[i+1:], d.kinds[i+1:]
				return names, dirents, infos, err
			}
			entry.typ, entry.info = info.Mode().Type(), info
			if mode == readdirFileInfo {
				infos = append(infos, info)
				continue
			}
		}
		dirents = append(dirents, entry)
	}
	d.names, d.kinds = nil, nil
	if n > 0 && len(names)+len(dirents)+len(infos) == 0 {
		err = io.EOF
	}
	return
}

type dirEntry struct {
	parent, name string
	typ          FileMode
	info         FileInfo
}

func (d *dirEntry) path() string   { return joinPath(d.parent, d.name) }
func (d *dirEntry) Name() string   { return d.name }
func (d *dirEntry) IsDir() bool    { return d.typ.IsDir() }
func (d *dirEntry) Type() FileMode { return d.typ }
func (d *dirEntry) String() string { return fs.FormatDirEntry(d) }

func (d *dirEntry) Info() (FileInfo, error) {
	if d.info != nil {
		return d.info, nil
	}
	return lstatNolog(d.path())
}
