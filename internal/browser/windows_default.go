//go:build windows

package browser

// windowsDefaultProgID baca ProgId default handler HTTP user dari
// registry (HKCU\...\UrlAssociations\http\UserChoice). Gagal baca → "".
import "golang.org/x/sys/windows/registry"

func windowsDefaultProgID() string {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\Shell\Associations\UrlAssociations\http\UserChoice`,
		registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	progID, _, err := k.GetStringValue("ProgId")
	if err != nil {
		return ""
	}
	return progID
}
