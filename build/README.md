# Wails v3 build assets

Run `wails3 build` from the repository root. The [build guide](../docs/BUILDING.md)
covers dependencies, platform packages, signing and release checks.

- [Taskfile.yml](Taskfile.yml) generates interfaces before compiling the frontend
  and embedding its output. [check-bindings.sh](check-bindings.sh) checks a
  fresh directory for missing, changed or extra files.
- [config.yml](config.yml) configures the development loop and Vite port.
- [Linux](linux/Taskfile.yml) supports GTK4 and GTK3. The distribution script
  uses GTK4. [Smoke](linux/smoke.py) and [recovery](linux/recovery.py) use
  throwaway X11 displays and workspaces.
- [Windows](windows/Taskfile.yml) generates a temporary resource object from
  the manifest, icon and version file. [NSIS](windows/installer/project.nsi)
  consumes the executable and WebView2 bootstrapper during packaging.
- [macOS](darwin/Taskfile.yml) builds the native executable. [release.sh](release.sh)
  adds the other architecture, [plist](darwin/Info.plist) and application icon.
  The [startup check](darwin/smoke.py) uses a disposable workspace.

The files in this directory are maintained in Git. Generated packages stay under
`build/bin` or an external output directory.
