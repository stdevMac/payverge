import { useEffect, useRef, useState } from "react";
import type { Bundle, MenuCategory } from "@/api/business";

/**
 * Names and descriptions as the restaurant wrote them, by dish id and
 * `bundle:<id>`. Staff and the printed menu use them, so a search must find
 * them in every language. They are fetched once, and only when a guest who
 * reads a translation searches (`active`).
 */
export function useOriginalMenuTexts({
  active,
  scope,
  load,
}: {
  active: boolean;
  /** The menu the texts belong to. */
  scope: string;
  load: () => Promise<{
    categories?: MenuCategory[] | null;
    bundles?: Bundle[] | null;
  }>;
}): ReadonlyMap<string, string[]> | null {
  const [result, setResult] = useState<{
    scope: string;
    texts: ReadonlyMap<string, string[]>;
  } | null>(null);
  const latestLoad = useRef(load);
  latestLoad.current = load;
  const isLoaded = result?.scope === scope;

  useEffect(() => {
    if (!active || isLoaded) return;
    let cancelled = false;
    latestLoad
      .current()
      .then(({ categories, bundles }) => {
        if (cancelled) return;
        const texts = new Map<string, string[]>();
        for (const item of (categories ?? []).flatMap((c) => c.items ?? [])) {
          if (item.id) texts.set(item.id, [item.name, item.description]);
        }
        for (const bundle of bundles ?? []) {
          texts.set(`bundle:${bundle.id}`, [bundle.name, bundle.description]);
        }
        setResult({ scope, texts });
      })
      .catch(() => {
        // The translated names still match; the next search tries again.
      });
    return () => {
      cancelled = true;
    };
  }, [active, isLoaded, scope]);

  return isLoaded ? result.texts : null;
}
