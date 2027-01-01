import { objectNames, setTransport } from "@wailsio/runtime";

type Pending = { resolve: (value: unknown) => void; reject: (error: Error) => void };
type Dispatcher = { _wails: { dispatchWailsEvent(event: { name: string; data: unknown }): void } };

// Use Wails' transport seam, so the browser runs the generated desktop
// bindings verbatim. Each connection owns its PTY and pending calls.
export function connect(disconnected: () => void): Promise<void> {
  const socket = new WebSocket(`wss://${location.host}/api/socket`);
  const pending = new Map<number, Pending>();
  let seq = 0;
  let connected = false;
  return new Promise((resolve, reject) => {
    socket.onopen = () => {
      connected = true;
      setTransport({
        async call(object, _method, _window, args) {
          // Native events/window operations have no host-side effect here.
          if (object !== objectNames.Call) return null;
          if (socket.readyState !== WebSocket.OPEN) throw new Error("Connection closed");
          const id = ++seq;
          const frame = JSON.stringify({ id, method: args.methodID, args: args.args ?? [] });
          return new Promise((resolve, reject) => {
            socket.send(frame);
            pending.set(id, { resolve, reject });
          });
        },
      });
      resolve();
    };
    socket.onmessage = ({ data: raw }) => {
      const { id, event, data, error } = JSON.parse(raw);
      if (event) {
        (window as unknown as Dispatcher)._wails.dispatchWailsEvent({ name: event, data });
        return;
      }
      const call = pending.get(id);
      pending.delete(id);
      if (error) call?.reject(new Error(error));
      else call?.resolve(data);
    };
    socket.onclose = () => {
      const error = new Error("Connection closed");
      for (const call of pending.values()) call.reject(error);
      pending.clear();
      // Never replay in-flight actions after a reconnect.
      if (connected) disconnected();
      else reject(error);
    };
    window.addEventListener("pagehide", () => socket.close(), { once: true });
  });
}
