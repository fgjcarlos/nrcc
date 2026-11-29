package service

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

const tmpfsMagic = 0x01021994

// prepareSFTPArgs writes configured OpenSSH identity material only to tmpfs.
// The files are private to this invocation and removed when restic exits.
func (p *ResticProvider) prepareSFTPArgs() (string, func(), error) {
	if p.SSHPrivateKey == "" && p.SSHKnownHosts == "" {
		return "", func() {}, nil
	}
	if p.SSHPrivateKey == "" || p.SSHKnownHosts == "" {
		return "", func() {}, errors.New("invalid SFTP SSH identity")
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/dev/shm", &stat); err != nil || uint64(stat.Type) != tmpfsMagic {
		return "", func() {}, errors.New("memory-backed SFTP identity storage unavailable")
	}
	dir, err := os.MkdirTemp("/dev/shm", "nrcc-restic-")
	if err != nil {
		return "", func() {}, errors.New("memory-backed SFTP identity storage unavailable")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	identity := filepath.Join(dir, "identity")
	knownHosts := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(identity, []byte(p.SSHPrivateKey), 0o600); err != nil {
		cleanup()
		return "", func() {}, errors.New("prepare SFTP SSH identity failed")
	}
	if err := os.WriteFile(knownHosts, []byte(p.SSHKnownHosts+"\n"), 0o600); err != nil {
		cleanup()
		return "", func() {}, errors.New("prepare SFTP SSH identity failed")
	}
	return "-F /dev/null -i " + identity + " -o UserKnownHostsFile=" + knownHosts + " -o GlobalKnownHostsFile=/dev/null -o StrictHostKeyChecking=yes -o BatchMode=yes -o IdentitiesOnly=yes -o NumberOfPasswordPrompts=0", cleanup, nil
}
