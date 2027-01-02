import { desktopTransport } from "./transport";

/** Subscribe to one event. The returned disposer releases only this listener. */
export function onEvent<T>(name: string, receive: (payload: T) => void): () => void {
  return desktopTransport.subscribe(name, receive);
}
