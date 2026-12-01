//go:build windows

package webchat

import (
	"errors"
	"strings"

	"win7harness/internal/core"
)

// portableStatus returns the portable-mode password state to the page. It is
// deliberately read-only: the WebView page must never decide whether secrets
// are available without asking the backend.
func (b *Backend) portableStatus() map[string]interface{} {
	return map[string]interface{}{
		"mode":         core.PortableMode(),
		"present":      core.PortableSecretsPresent(),
		"locked":       core.PortableSecretsLocked(),
		"password_set": core.PortablePasswordSet(),
	}
}

func (b *Backend) portableSettings() map[string]interface{} {
	return map[string]interface{}{
		"portable_mode":         core.PortableMode(),
		"portable_present":      core.PortableSecretsPresent(),
		"portable_locked":       core.PortableSecretsLocked(),
		"portable_password_set": core.PortablePasswordSet(),
	}
}

// unlockPortable decrypts the provider keys kept in config.json. The global
// config snapshot is replaced by core, so the backend must clone it before
// rebuilding the engine; otherwise the engine still sees the locked config.
func (b *Backend) unlockPortable(password string) (map[string]interface{}, error) {
	if !core.PortableMode() {
		return nil, errors.New("当前不是便携模式")
	}
	if err := core.UnlockPortableSecrets(password); err != nil {
		return nil, err
	}
	if snap := core.Get(); snap != nil {
		b.cfg = snap.Clone()
	}
	if b.eng != nil && b.eng.Running() {
		return b.state(), nil
	}
	if err := b.startEngine(b.activeSession()); err != nil {
		return nil, err
	}
	return b.state(), nil
}

// setPortablePassword records the U-disk password for this process. The next
// config.Save call encrypts the in-memory provider keys. It intentionally does
// not save immediately: the caller may be in the middle of editing settings.
func (b *Backend) setPortablePassword(password string) (map[string]interface{}, error) {
	if !core.PortableMode() {
		return nil, errors.New("当前不是便携模式")
	}
	password = strings.TrimSpace(password)
	if len([]rune(password)) < 8 {
		return nil, errors.New("密码至少 8 个字符")
	}
	if err := core.SetPortablePassword(password); err != nil {
		return nil, err
	}
	return b.portableStatus(), nil
}

// clearPortableSecrets forgets the encrypted keys. This is the WebView
// equivalent of the old GDI "忘记密码" action.
func (b *Backend) clearPortableSecrets() (map[string]interface{}, error) {
	if !core.PortableMode() {
		return nil, errors.New("当前不是便携模式")
	}
	if err := core.ClearPortableSecrets(); err != nil {
		return nil, err
	}
	if snap := core.Get(); snap != nil {
		b.cfg = snap.Clone()
	}
	if b.cfg != nil {
		_ = b.cfg.Save()
	}
	if b.eng != nil && !b.eng.Running() {
		_ = b.startEngine(b.activeSession())
	}
	return b.state(), nil
}
