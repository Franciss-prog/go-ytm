//go:build windows

package notify

import (
	"context"
	"encoding/base64"
	"log/slog"
	"os/exec"
	"strings"
	"unicode/utf16"
)

// toastAppID is the PowerShell AUMID: an unregistered app id shows no toast.
const toastAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// windowsBackend shows notifications with a WinRT toast run by PowerShell.
type windowsBackend struct{ log *slog.Logger }

func open(log *slog.Logger) (Backend, error) { return &windowsBackend{log: log}, nil }

// Notify runs a PowerShell script (UTF-16LE, -EncodedCommand) that shows a
// ToastText02 toast. The expire timeout is ignored by Windows.
func (b *windowsBackend) Notify(ctx context.Context, n Notification) error {
	script := `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] > $null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('<toast><visual><binding template="ToastText02"><text id="1">` + xmlEscape(n.Summary) + `</text><text id="2">` + xmlEscape(n.Body) + `</text></binding></visual></toast>')
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` + toastAppID + `').Show($toast)`
	enc := base64.StdEncoding.EncodeToString(utf16LE(script))
	if err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-EncodedCommand", enc).Run(); err != nil {
		b.log.Debug("notify: powershell toast", "err", err)
		return err
	}
	return nil
}

// Close is a no-op.
func (b *windowsBackend) Close() error { return nil }

func utf16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		b[2*i] = byte(c)
		b[2*i+1] = byte(c >> 8)
	}
	return b
}

func xmlEscape(s string) string {
	return strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;",
	).Replace(s)
}
