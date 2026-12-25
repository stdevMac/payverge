"use client";

import React from "react";
import { X } from "lucide-react";

export interface MenuFilterTogglesProps {
  filters: string[];
  selected: Set<string>;
  getLabel: (filter: string) => string;
  onToggle: (filter: string) => void;
  groupLabel: string;
  id?: string;
}

/**
 * One titled group of filter toggles for the guest menus (GUEST-005).
 * Native buttons with aria-pressed — not clickable div/Chip shells.
 */
export function MenuFilterToggles({
  filters,
  selected,
  getLabel,
  onToggle,
  groupLabel,
  id,
}: MenuFilterTogglesProps) {
  if (filters.length === 0) return null;

  return (
    <div
      id={id}
      className="flex flex-wrap gap-2"
      role="group"
      aria-label={groupLabel}
      data-testid="menu-filter-toggles"
    >
      <p className="w-full text-sm font-medium text-ink-800" aria-hidden>
        {groupLabel}
      </p>
      {filters.map((filter) => {
        const isSelected = selected.has(filter);
        return (
          <button
            key={filter}
            type="button"
            aria-pressed={isSelected}
            onClick={() => onToggle(filter)}
            className={`inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3 py-1.5 text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand focus-visible:ring-offset-2 ${
              isSelected
                ? "border-brand bg-brand text-white"
                : "border-warm-200 bg-white text-ink-600 hover:border-ink-300 hover:text-ink-900"
            }`}
          >
            {getLabel(filter)}
            {isSelected ? (
              <X
                className="h-3.5 w-3.5 opacity-90"
                strokeWidth={2}
                aria-hidden
              />
            ) : null}
          </button>
        );
      })}
    </div>
  );
}
