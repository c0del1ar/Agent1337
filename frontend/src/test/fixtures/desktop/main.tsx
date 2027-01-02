// Separate Vite entry for manual inspection. Never import it from the app.
import { createRoot } from "react-dom/client";
import "@fontsource-variable/inter/wght.css";
import "@fontsource-variable/jetbrains-mono/wght.css";
import "@fontsource-variable/space-grotesk/wght.css";
import "../../../design/tokens.css";
import "../../../design/base.css";
import "../../../app/shell.css";
import "../../../app/compositor.css";
import "../../../app/premium.css";
import "../../../app/phantom.css";
import "../../../app/settings.css";
import { hasNativeChannel, installDesktop } from "../../../lib/wails/transport";
import { DesktopCatalog, selectFixture } from "./DesktopCatalog";

if (!import.meta.env.DEV || hasNativeChannel()) throw new Error("Open this test fixture in a standalone development browser.");
// Keep settings and project operations synthetic even when this origin has
// previously hosted the browser development version of the application.
installDesktop({ methods: {
  SettingsGet: async () => ({}),
  SettingsSave: async (settings: object) => settings,
  WorkspaceAdd: async () => null,
  WorkspaceCreate: async () => {
    await new Promise(resolve => setTimeout(resolve, 500));
    throw new Error("This sample project already exists.");
  },
} });
selectFixture("Ready");
createRoot(document.getElementById("root")!).render(<DesktopCatalog />);
