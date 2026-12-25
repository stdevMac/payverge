import React from "react";
import { findSameName, freeTableName } from "./tableNames";

interface DuplicateNameHintProps {
  name: string;
  /** Names of the venue's other tables. */
  otherNames: readonly string[];
  onUse: (suggestion: string) => void;
  /** Resolves `duplicateName.*`. */
  t: (key: string, params?: Record<string, string | number>) => string;
}

/**
 * Two tables with one name print two identical cards. This warns and offers a
 * free name; it does not block, because venues already have such tables.
 */
export default function DuplicateNameHint({
  name,
  otherNames,
  onUse,
  t,
}: DuplicateNameHintProps) {
  const same = findSameName(name, otherNames);
  const suggestion = same ? freeTableName(name, otherNames) : "";
  return (
    <div role="status">
      {same ? (
        <p className="text-sm text-amber-800">
          {t("duplicateName.warning", { name: same })}{" "}
          <button
            type="button"
            // Keep the focus in the name field: leaving it saves the name as typed.
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => onUse(suggestion)}
            className="inline-flex min-h-11 items-center rounded font-medium underline underline-offset-2 hover:text-amber-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-0"
          >
            {t("duplicateName.use", { suggestion })}
          </button>
        </p>
      ) : null}
    </div>
  );
}
