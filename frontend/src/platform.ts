import { Browser, Clipboard, Events, System } from "@wailsio/runtime";
import "../bindings/events";

// The generated event module augments Events.CustomEvents, so the event name
// and the handler's payload type come from the same declaration.

/**
 * Subscribes to a generated custom event and unwraps the event payload.
 * Returns the function that unsubscribes the listener.
 */
export function onEvent<E extends keyof Events.CustomEvents>(
  name: E,
  handler: (payload: Events.CustomEvents[E]) => void,
): () => void {
  return Events.On(name, (event) => handler(event.data));
}

export function openURL(url: string): Promise<void> {
  return Browser.OpenURL(url);
}

export function copyText(text: string): Promise<boolean> {
  return Clipboard.SetText(text).then(
    () => true,
    () => false,
  );
}

// System.IsWindows() reads a value Wails injects only after the page has
// loaded, so it is false while the app first renders. Ask the backend instead.
export function isWindows(): Promise<boolean> {
  return System.Environment().then(
    (env) => env.OS === "windows",
    () => false,
  );
}
