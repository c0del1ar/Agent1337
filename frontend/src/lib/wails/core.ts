import { desktopTransport } from "./transport";

export const hasBackend = desktopTransport.hasBackend;
export const callBinding = desktopTransport.invoke;
export const openExternalURL = desktopTransport.openExternalURL;

/** Normalize a nil Go slice to an empty array at the desktop boundary. */
export function asArray<T>(value: T[] | null | undefined): T[] {
  return Array.isArray(value) ? value : [];
}
