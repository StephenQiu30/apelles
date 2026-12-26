'use client';

import {
  createContext,
  useContext,
  useState,
  useCallback,
  useMemo,
  useSyncExternalStore,
  type SetStateAction,
} from 'react';
import {toast} from 'sonner';
import type {Material} from './context';

export const AccountContext = createContext<string | null>(null);

function subscribe(listener: () => void) {
  window.addEventListener('storage', listener);
  window.addEventListener('apelles:local', listener);
  return () => {
    window.removeEventListener('storage', listener);
    window.removeEventListener('apelles:local', listener);
  };
}
const serverSnapshot = () => null;

export type LocalSetter<T> = (value: SetStateAction<T>) => boolean;
function isMaterial(value: unknown): value is Material {
  if (!value || typeof value !== 'object') return false;
  const item = value as Partial<Material>;
  return (
    typeof item.id === 'string' &&
    typeof item.title === 'string' &&
    typeof item.text === 'string' &&
    [item.author, item.url, item.collection, item.sourceId].every(
      (field) => field === undefined || typeof field === 'string',
    )
  );
}
export function useLocalState<T>(key: string, initial: T): [T, LocalSetter<T>] {
  const account = useContext(AccountContext);
  const storageKey = 'apelles:social:v1:' + account + ':' + key;
  const [fallback] = useState(() => initial);
  const read = useCallback(() => {
    try {
      return localStorage.getItem(storageKey);
    } catch {
      return null;
    }
  }, [storageKey]);
  const raw = useSyncExternalStore(subscribe, read, serverSnapshot);
  const decode = useCallback(
    (data: string | null): T => {
      if (data === null) return fallback;
      try {
        const value = JSON.parse(data);
        if (
          fallback !== null &&
          (typeof value !== typeof fallback ||
            value === null ||
            Array.isArray(value) !== Array.isArray(fallback))
        )
          return fallback;
        if (key === 'materials')
          return (Array.isArray(value) ? value.filter(isMaterial) : []) as T;
        return value as T;
      } catch {
        return fallback;
      }
    },
    [fallback, key],
  );
  const state = useMemo(() => decode(raw), [raw, decode]);
  const update = useCallback<LocalSetter<T>>(
    (next) => {
      const value =
        typeof next === 'function'
          ? (next as (prev: T) => T)(decode(read()))
          : next;
      try {
        localStorage.setItem(storageKey, JSON.stringify(value));
        window.dispatchEvent(new Event('apelles:local'));
        return true;
      } catch {
        toast.error('本机保存失败，请检查浏览器存储权限和剩余空间');
        return false;
      }
    },
    [storageKey, read, decode],
  );
  if (account === null) throw new Error('缺少账户范围');
  return [state, update];
}
