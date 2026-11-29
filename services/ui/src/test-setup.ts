import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

// Node 25+ exposes an experimental `localStorage` global that is undefined without
// --localstorage-file and shadows jsdom's implementation. Provide an in-memory Storage
// so components reading `localStorage` behave as they do in browsers.
function createMemoryStorage(): Storage {
  const entries = new Map<string, string>();
  return {
    get length() {
      return entries.size;
    },
    clear: () => entries.clear(),
    getItem: (key: string) => (entries.has(key) ? (entries.get(key) ?? null) : null),
    key: (index: number) => Array.from(entries.keys())[index] ?? null,
    removeItem: (key: string) => {
      entries.delete(key);
    },
    setItem: (key: string, value: string) => {
      entries.set(key, String(value));
    },
  };
}

if (typeof window !== "undefined" && globalThis.localStorage === undefined) {
  Object.defineProperty(globalThis, "localStorage", {
    value: createMemoryStorage(),
    configurable: true,
    writable: true,
  });
}

afterEach(() => {
  cleanup();
});