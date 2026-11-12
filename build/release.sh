#!/usr/bin/env bash
# Release build Agent1337 — obfuscasi garble dengan seed tercatat +
# packaging per OS + signing/notarization (PLAN/07 §6.2).
#
# Pola seed: acak per build (anti-diff antar rilis), lalu disimpan ke
# build/bin/agent1337.seed sehingga binary rilis bisa dibangun ulang
# persis untuk debugging. Override: GARBLE_SEED=<hex> ./build/release.sh
#
# Flag garble:
#   -literals  enkripsi string literal (symbol, path, pesan internal)
#   -tiny      buang DWARF/panic info (binary lebih kecil, trace minim)
#   -seed=<n>  seed eksplisit — deterministik antar build dengan seed sama
#
# Build tag WebKitGTK (webkit2_41) sudah dari wails.json "build:tags".
# Butuh: wails CLI + garble di PATH (go install mvdan.cc/garble@latest).
#
# ============ signing & notarization (semua OPSIONAL) ============
# Sertifikat tidak di-commit; tanpa env di bawah, build tetap jalan
# sebagai UNSIGNED dengan peringatan keras — jangan pernah rilis publik
# tanpa tanda tangan.
#
# macOS (build di macOS runner):
#   MACOS_CODESIGN_IDENT         identitas "Developer ID Application: ..." di keychain
#   APPLE_ID                     akun App Store Connect (notarytool)
#   APPLE_APP_SPECIFIC_PASSWORD  app-specific password
#   APPLE_TEAM_ID                team ID
#   RELEASE_VERSION              versi untuk nama DMG (default 0.0.0-dev)
#
# Linux (build di Linux runner):
#   RELEASE_VERSION              versi untuk paket .deb (default 0.0.0-dev)

set -euo pipefail
cd "$(dirname "$0")/.."

command -v wails >/dev/null 2>&1 || { echo "error: wails CLI not in PATH" >&2; exit 1; }
command -v garble >/dev/null 2>&1 || { echo "error: garble not in PATH (go install mvdan.cc/garble@latest)" >&2; exit 1; }

if [[ -n "${GARBLE_SEED:-}" ]]; then
    SEED="$GARBLE_SEED"
else
    # garble -seed mengharapkan string base64 dari 8 bytes (mis. o9WDTZ4CN4w).
    SEED="$(head -c 8 /dev/urandom | base64 | tr -d '=\n')"
fi

VERSION="${RELEASE_VERSION:-0.0.0-dev}"
mkdir -p build/bin
echo "[release] version: ${VERSION}"
echo "[release] garble seed: ${SEED}"

wails build -obfuscated -garbleargs "-literals -tiny -seed=${SEED}" "$@"

printf '%s' "$SEED" > build/bin/agent1337.seed

# ============ macOS: codesign → notarize → staple → DMG ============
package_macos() {
    local app="build/bin/agent1337.app"
    if [[ ! -d "$app" ]]; then
        echo "WARNING [macos]: $app tidak ada — packaging dilewati" >&2
        return 0
    fi

    if [[ -n "${MACOS_CODESIGN_IDENT:-}" ]]; then
        echo "[macos] codesign: ${MACOS_CODESIGN_IDENT}"
        codesign --force --deep --options runtime --timestamp \
            --sign "$MACOS_CODESIGN_IDENT" "$app"
    else
        echo "WARNING [macos]: MACOS_CODESIGN_IDENT tidak diset — build UNSIGNED. " \
             "Gatekeeper akan menolak .app ini; jangan distribusikan." >&2
    fi

    if [[ -n "${APPLE_ID:-}" && -n "${APPLE_APP_SPECIFIC_PASSWORD:-}" && -n "${APPLE_TEAM_ID:-}" ]]; then
        local profile="agent1337-notary-$$"
        xcrun notarytool store-credentials "$profile" \
            --apple-id "$APPLE_ID" \
            --password "$APPLE_APP_SPECIFIC_PASSWORD" \
            --team-id "$APPLE_TEAM_ID"
        local zip="build/bin/agent1337-notarize.zip"
        ditto -c -k --keepParent "$app" "$zip"
        xcrun notarytool submit "$zip" --keychain-profile "$profile" --wait
        xcrun stapler staple "$app"
        rm -f "$zip"
        echo "[macos] notarized + stapled"
    else
        echo "WARNING [macos]: kredensial notarytool tidak lengkap — skip notarization " \
             "(macOS tanpa notarization = peringatan Gatekeeper untuk user)." >&2
    fi

    local dmg="build/bin/agent1337-${VERSION}.dmg"
    rm -f "$dmg"
    hdiutil create -volname "Agent1337" -srcfolder "$app" -ov -format UDZO "$dmg"
    cp "$dmg" "build/bin/agent1337-darwin-universal.dmg"
    echo "[macos] DMG: $dmg & agent1337-darwin-universal.dmg"
}

# ============ Linux: universal portable bundle + tarball + .deb ============
package_linux() {
    local bin="build/bin/agent1337"
    if [[ ! -f "$bin" ]]; then
        echo "WARNING [linux]: binary tidak ada — packaging dilewati" >&2
        return 0
    fi

    # Buat direktori distribusi portabel universal untuk semua distro Linux
    local dist="build/bin/agent1337-linux-portable"
    rm -rf "$dist"
    mkdir -p "$dist"
    cp "$bin" "$dist/agent1337"
    chmod +x "$dist/agent1337"

    if [[ -f "build/appicon.png" ]]; then
        cp "build/appicon.png" "$dist/agent1337.png"
    fi

    # Desktop entry XDG standar untuk launcher aplikasi (GNOME, KDE, XFCE, Cinnamon, dll.)
    cat > "$dist/agent1337.desktop" <<EOF
[Desktop Entry]
Name=Agent1337
Comment=Autonomous Security Investigation & Purple Teaming Harness
Exec=agent1337 %U
Icon=agent1337
Terminal=false
Type=Application
Categories=Security;Development;
EOF

    # Script instalasi user-space mandiri (tanpa sudo) yang bekerja di distro apapun (Fedora, Arch, RHEL, openSUSE, Alpine, dll.)
    cat > "$dist/install.sh" <<'EOF'
#!/usr/bin/env bash
set -e
TARGET_BIN="${HOME}/.local/bin"
TARGET_APPS="${HOME}/.local/share/applications"
TARGET_ICONS="${HOME}/.local/share/icons/hicolor/256x256/apps"

mkdir -p "$TARGET_BIN" "$TARGET_APPS" "$TARGET_ICONS"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

cp "$SCRIPT_DIR/agent1337" "$TARGET_BIN/agent1337"
chmod +x "$TARGET_BIN/agent1337"

if [ -f "$SCRIPT_DIR/agent1337.png" ]; then
    cp "$SCRIPT_DIR/agent1337.png" "$TARGET_ICONS/agent1337.png"
fi

cat > "$TARGET_APPS/agent1337.desktop" <<DESK
[Desktop Entry]
Name=Agent1337
Comment=Autonomous Security Investigation & Purple Teaming Harness
Exec=$TARGET_BIN/agent1337 %U
Icon=agent1337
Terminal=false
Type=Application
Categories=Security;Development;
DESK

echo "[Agent1337] Berhasil terpasang di $TARGET_BIN/agent1337"
echo "[Agent1337] Shortcut desktop ditambahkan ke menu aplikasi."
echo "[Agent1337] Pastikan ~/.local/bin ada di variabel PATH Anda."
EOF
    chmod +x "$dist/install.sh"

    # Tarball portabel mandiri (nama berversi dan nama kanonikal untuk gateway)
    tar -czf "build/bin/agent1337-${VERSION}-linux.tar.gz" -C "$dist" .
    cp "build/bin/agent1337-${VERSION}-linux.tar.gz" "build/bin/agent1337-linux-x86_64.tar.gz"
    echo "[linux] tarball universal: build/bin/agent1337-${VERSION}-linux.tar.gz & build/bin/agent1337-linux-x86_64.tar.gz"

    # Paket Debian/Ubuntu jika dpkg-deb tersedia
    if command -v dpkg-deb >/dev/null 2>&1; then
        local stage
        stage="$(mktemp -d)"
        mkdir -p "$stage/DEBIAN" "$stage/usr/bin" "$stage/usr/share/applications" "$stage/usr/share/icons/hicolor/256x256/apps"
        install -m 0755 "$bin" "$stage/usr/bin/agent1337"
        if [[ -f "build/appicon.png" ]]; then
            install -m 0644 "build/appicon.png" "$stage/usr/share/icons/hicolor/256x256/apps/agent1337.png"
        fi
        cp "$dist/agent1337.desktop" "$stage/usr/share/applications/agent1337.desktop"
        local deb_version="${VERSION#v}"
        deb_version="${deb_version#V}"
        cat > "$stage/DEBIAN/control" <<EOF
Package: agent1337
Version: ${deb_version}
Section: utils
Priority: optional
Architecture: $(dpkg --print-architecture)
Maintainer: c0del1ar <aryakrishna436@gmail.com>
Depends: libgtk-3-0, libwebkit2gtk-4.1-0
Description: Chat-driven security toolkit
 Local-first agent with audited shell execution, multi-agent runtime,
 and purple-team tooling.
EOF
        dpkg-deb --build --root-owner-group "$stage" "build/bin/agent1337_${deb_version}.deb"
        cp "build/bin/agent1337_${deb_version}.deb" "build/bin/agent1337-linux-amd64.deb"
        rm -rf "$stage"
        echo "[linux] deb: build/bin/agent1337_${deb_version}.deb & agent1337-linux-amd64.deb"
    else
        echo "WARNING [linux]: dpkg-deb tidak ada — .deb dilewati (tarball tetap dibuat)." >&2
    fi
}

case "$(uname -s)" in
    Darwin)
        package_macos
        cp build/bin/agent1337.seed build/bin/agent1337-macos.seed
        rm -f build/bin/agent1337.seed
        echo "[release] done: macOS (seed tersimpan di build/bin/agent1337-macos.seed)"
        ;;
    Linux)
        package_linux
        cp build/bin/agent1337.seed build/bin/agent1337-linux.seed
        rm -f build/bin/agent1337.seed
        echo "[release] done: Linux (seed tersimpan di build/bin/agent1337-linux.seed)"
        ;;
    *) echo "[release] OS $(uname -s): packaging dilewati (Windows pakai release.ps1)" ;;
esac
