import { useState } from "react";
import { auditExport } from "../../../lib/wails";

export function usePrivacySettings() {
  const [exportMsg, setExportMsg] = useState<string | null>(null);

  const exportAuditLog = async () => {
    setExportMsg(null);
    try {
      const path = await auditExport();
      if (path) setExportMsg(`Exported to ${path}`);
    } catch (err) {
      setExportMsg(String(err));
    }
  };

  return { exportMsg, exportAuditLog };
}
