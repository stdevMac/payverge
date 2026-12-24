/**
 * Browser storage that never throws. Reading `window.localStorage` itself fails
 * when the visitor blocks site data, and it can be null in in-app browsers, so
 * an unguarded call takes down the page. Without storage nothing is remembered.
 */
export interface SafeStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

function safeStorage(open: () => Storage): SafeStorage {
  const attempt = <T>(action: (storage: Storage) => T): T | null => {
    try {
      return action(open());
    } catch {
      return null;
    }
  };
  return {
    getItem: (key) => attempt((storage) => storage.getItem(key)),
    setItem: (key, value) => {
      attempt((storage) => storage.setItem(key, value));
    },
    removeItem: (key) => {
      attempt((storage) => storage.removeItem(key));
    },
  };
}

export const safeLocalStorage = safeStorage(() => window.localStorage);
export const safeSessionStorage = safeStorage(() => window.sessionStorage);
