"use client";

import React from "react";
import { Plus } from "lucide-react";

const STARTERS = ["starters", "mains", "drinks", "desserts"] as const;

interface CategoryChipsProps {
  tString: (key: string) => string;
  onPick: (name: string) => void;
  /** Categories the menu has already; they are not suggested again. */
  taken?: { name: string }[];
}

/** One-tap names for the categories nearly every menu has. */
export default function CategoryChips({ tString, onPick, taken }: CategoryChipsProps) {
  const used = new Set(taken?.map(({ name }) => name.trim().toLocaleLowerCase()));
  const names = STARTERS.map((key) => tString(`starterCategories.${key}`)).filter(
    (name) => !used.has(name.toLocaleLowerCase()),
  );
  if (names.length === 0) return null;
  return (
    <div
      role="group"
      aria-label={tString("starterCategories.label")}
      className="flex flex-wrap gap-2"
    >
      {names.map((name) => (
        <button
          key={name}
          type="button"
          onClick={() => onPick(name)}
          className="inline-flex min-h-11 items-center gap-1.5 rounded-full border border-warm-300 bg-white px-3.5 text-sm font-medium text-ink-700 transition-colors hover:bg-warm-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-8"
        >
          <Plus className="h-3.5 w-3.5 text-ink-500" aria-hidden />
          {name}
        </button>
      ))}
    </div>
  );
}
