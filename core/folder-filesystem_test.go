package core

import "testing"

// The mount that holds a folder is the one with the longest mount point it
// lies in; a mount point with a space is escaped in the table.
func TestMountFileSystemPicksTheInnermostMount(t *testing.T) {
	mounts := "/dev/sda1 / ext4 rw 0 0\n" +
		"server:/export /mnt/nas nfs4 rw 0 0\n" +
		"user@host:/data /mnt/nas-ssh fuse.sshfs rw 0 0\n" +
		"//srv/share /mnt/my\\040share cifs rw 0 0\n"
	for path, want := range map[string]string{
		"/home/u/backups":           "ext4",
		"/mnt/nas":                  "nfs4",
		"/mnt/nas/eln/snapshots":    "nfs4",
		"/mnt/nas-ssh/eln":          "fuse.sshfs",
		"/mnt/nasty":                "ext4",
		"/mnt/my share/eln-archive": "cifs",
	} {
		if got := mountFileSystem(mounts, path); got != want {
			t.Errorf("mountFileSystem(%q) = %q, want %q", path, got, want)
		}
	}
	if NetworkFileSystems["nfs4"] != "NFS" || NetworkFileSystems["fuse.sshfs"] != "sshfs" || NetworkFileSystems["ext4"] != "" {
		t.Error("NetworkFileSystems words the types wrongly")
	}
}
