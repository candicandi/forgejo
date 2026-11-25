// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

// Access to the per-user event stream (/user/events) through the shared worker
// in features/eventsource.sharedworker.js. One worker connection is shared by
// all features of the page (and by all tabs of the browser).

type UserEventHandler = (data: string) => void;

interface SubscribeOptions {
  // called when the browser turns out not to be able to use the event stream after all,
  // so that the caller can fall back to polling
  onUnavailable?: () => void;
}

// event types the worker listens to without being asked
const builtinEventTypes = new Set(['open', 'close', 'logout', 'notification-count', 'stopwatches', 'error']);

let port: MessagePort | null = null;
const handlers = new Map<string, Set<UserEventHandler>>();
const unavailableCallbacks = new Set<() => void>();
let unavailable = false;

// isUserEventStreamEnabled returns whether the event stream can be used on this page
export function isUserEventStreamEnabled(): boolean {
  const {notificationSettings} = window.config;
  return notificationSettings.EventSourceUpdateTime > 0 && Boolean(window.EventSource) && Boolean(window.SharedWorker);
}

function closePort() {
  if (!port) return;
  port.postMessage({type: 'close'});
  port.close();
  port = null;
}

function onWorkerMessage(event: MessageEvent) {
  const type = event.data?.type;
  if (!type) {
    console.error('unknown worker message event', event);
    return;
  }

  switch (type) {
    case 'no-event-source':
      // browser doesn't support EventSource in the worker
      if (unavailable) return;
      unavailable = true;
      for (const cb of unavailableCallbacks) cb();
      return;
    case 'error':
      console.error('worker port event error', event.data);
      return;
    case 'logout':
      if (event.data.data === 'here') {
        closePort();
        window.location.href = `${window.location.origin}${window.config.appSubUrl}/`;
        return;
      }
      break;
    case 'close':
      closePort();
      break;
  }

  for (const handler of handlers.get(type) ?? []) {
    try {
      handler(event.data.data);
    } catch (error) {
      console.error(error, event);
    }
  }
}

function ensurePort(): MessagePort {
  if (port) return port;

  const {appSubUrl, assetVersionEncoded} = window.config;
  const worker = new SharedWorker(`${__webpack_public_path__}js/eventsource.sharedworker.js?v=${assetVersionEncoded}`, 'notification-worker');
  worker.addEventListener('error', (event) => {
    console.error('worker error', event);
  });
  port = worker.port;
  port.addEventListener('messageerror', () => {
    console.error('unable to deserialize message');
  });
  port.addEventListener('message', onWorkerMessage);
  port.addEventListener('error', (e) => {
    console.error('worker port error', e);
  });
  port.postMessage({
    type: 'start',
    url: `${window.location.origin}${appSubUrl}/user/events`,
  });
  port.start();
  window.addEventListener('beforeunload', closePort);
  return port;
}

// subscribeUserEvent calls handler with the data of every event of the given type
// sent to the current user. It returns false if the event stream can't be used,
// in which case the caller should fall back to polling.
export function subscribeUserEvent(type: string, handler: UserEventHandler, opts: SubscribeOptions = {}): boolean {
  if (!isUserEventStreamEnabled()) return false;

  const p = ensurePort();
  if (!handlers.has(type)) {
    handlers.set(type, new Set());
    if (!builtinEventTypes.has(type)) {
      p.postMessage({type: 'listen', eventType: type});
    }
  }
  handlers.get(type).add(handler);

  if (opts.onUnavailable) {
    if (unavailable) {
      opts.onUnavailable();
    } else {
      unavailableCallbacks.add(opts.onUnavailable);
    }
  }
  return true;
}
