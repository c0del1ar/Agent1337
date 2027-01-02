# Windows desktop shell validation

The first desktop-shell slice targets Windows 10 and 11. Automated tests cover policy, settings defaults, and build-tag compilation; run this checklist on a real signed/unsigned test build before release.

- Enable **Settings → General → Desktop & notifications** and confirm Windows permission/status is shown.
- Finish a task while the window is focused: no OS toast should appear.
- Hide or unfocus the window, then finish/fail a task: a privacy-safe toast appears; it contains no targets, URLs, credentials, or finding details.
- Create an approval-pending task: the toast opens the relevant task when clicked; it does not expose Approve/Deny buttons.
- Restart after interrupted running work: a generic recovery toast appears only when notifications are enabled.
- Enable **Close to tray**, close while work is active, and confirm the window hides while the task continues.
- Use the tray menu: Show/Hide, Active Tasks, Approval Inbox, Mark All Read, Quit.
- Repeat with a streaming chat and a queued message. When the tray is ready, choose Quit and verify Yes exits, No keeps work in the tray and Cancel leaves the window unchanged. Quit anyway must persist `failed` + `interrupted` for work that did not finish.
- Simulate a failed tray startup and verify a hidden autostart window becomes visible after five seconds. Without a ready tray, check that No keeps active work running and Yes quits.
- Launch a second process and confirm the existing instance is focused instead of opening a second SQLite/tray owner.
- Enable **Start at login**, sign out/in, and confirm the app starts hidden and remains available in the tray while idle.
- Disable/deny notifications and confirm the app falls back to in-app task feedback without repeated warning dialogs.
