# Windows desktop shell validation

The first desktop-shell slice targets Windows 10 and 11. Automated tests cover policy, settings defaults, and build-tag compilation; run this checklist on a real signed/unsigned test build before release.

Use a disposable Windows profile with synthetic data and the [Wails v3 packages](BUILDING.md).
Run the following checks separately for signed and unsigned builds.

- Launch the portable ZIP after extraction and confirm the executable version and application icon.
- Test the installer with WebView2 present and with the bootstrapper on a fresh VM.
- Upgrade a v2 installation. Verify one uninstall entry, working shortcuts and the original conversations. Uninstall and check the workspace and unrelated files remain. Test rollback with the saved v2 installer.

## Desktop behavior

- Enable **Settings → General → Desktop & notifications** and confirm Windows permission/status is shown.
- Finish a task while the window is focused: no OS toast should appear.
- Hide or unfocus the window, then finish/fail a task: a privacy-safe toast appears; it contains no targets, URLs, credentials, or finding details.
- Create an approval-pending task: the toast opens the relevant task when clicked; it does not expose Approve/Deny buttons.
- Restart after interrupted running work: a generic recovery toast appears only when notifications are enabled.
- Enable **Close to tray**, close while work is active, and confirm the window hides while the task continues.
- Use the tray menu: Show/Hide, Active Tasks, Approval Inbox, Mark All Read, Quit.
- Repeat with a streaming chat and a queued message. Choose Quit twice and verify one prompt. **No** (default) and Escape leave the window and work unchanged. **Keep running in tray** appears only with a ready tray. **Quit anyway** must persist `failed` + `interrupted` for unfinished tasks. Check that the process exits after workers finish.
- Test the Windows Yes/No fallback without TaskDialog support. No must be the default, and Yes must quit even with a tray available. No tray choice is available in the fallback.
- Open a file picker and request Quit. Cancel the picker, verify no new attachment and check focus. Request Quit again and verify the window responds.
- Simulate a failed tray startup and verify a hidden autostart window becomes visible after five seconds. Simulate tray loss while hidden and confirm the window reappears. Without a ready tray the prompt must have no hide option.
- Launch a second process and confirm the existing instance is focused instead of opening a second SQLite/tray owner.
- Enable **Start at login**, sign out/in, and confirm the app starts hidden and remains available in the tray while idle. Disable the preference again and verify removal of the Run entry. Simulate a settings write failure and verify the previous preference is restored.
- Disable/deny notifications and confirm the app falls back to in-app task feedback without repeated warning dialogs.
