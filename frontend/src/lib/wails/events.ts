// Typed Wails event subscription helper.

// ============ events ============
// Kontrak event: <domain>:<action> (PLAN 01 §5). Phase 0 belum ada
// event backend; tipe didefinisikan di sini agar komponen Phase 1+
// tinggal memakai. Wajib EventsOff saat unmount.

type EventCallback<T> = (payload: T) => void;

interface EventAPI {
  EventsOn: (name: string, cb: (...data: unknown[]) => void) => void;
  EventsOff: (name: string) => void;
}

function eventAPI(): EventAPI | null {
  return (window as { runtime?: EventAPI }).runtime ?? null;
}

/** Subscribe event Wails dengan tipe; mengembalikan fungsi unsubscribe. */
export function onEvent<T>(name: string, cb: EventCallback<T>): () => void {
  const api = eventAPI();
  if (!api) return () => undefined;
  api.EventsOn(name, (payload) => cb(payload as T));
  return () => api.EventsOff(name);
}
