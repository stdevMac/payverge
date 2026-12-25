"use client";

import React from "react";
import { Check, ChevronDown, ChevronRight, Circle } from "lucide-react";
import type { StepState } from "./setupGuide";

interface GuideRowProps {
  label: string;
  hint?: string;
  state: StepState;
  /** Spoken in place of the icon; leave out while the state is unknown. */
  stateLabel?: string;
  onSelect?: () => void;
  /** Opens in a new tab instead of calling onSelect. */
  href?: string;
  /** Set for a row that opens a panel under itself. */
  expanded?: boolean;
  testId?: string;
  children?: React.ReactNode;
}

const rowClass =
  "flex min-h-11 w-full items-center gap-3 rounded-lg px-2 py-2 text-left";
const actionClass = `${rowClass} transition-colors hover:bg-warm-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand`;

/** One step of the setup guide, as a full-width row. A finished step is plain text. */
export default function GuideRow({
  label,
  hint,
  state,
  stateLabel,
  onSelect,
  href,
  expanded,
  testId,
  children,
}: GuideRowProps) {
  const done = state === "done";
  const Icon = done ? Check : Circle;
  const Trailing = expanded === undefined ? ChevronRight : ChevronDown;
  const content = (
    <>
      <Icon
        aria-hidden="true"
        className={`h-5 w-5 flex-shrink-0 ${done ? "text-brand" : "text-warm-400"}`}
      />
      <span className="min-w-0 flex-1">
        <span
          className={`block text-sm font-medium ${done ? "text-ink-600" : "text-ink-900"}`}
        >
          {label}
        </span>
        {hint ? (
          <span className="block text-sm leading-5 text-ink-600">{hint}</span>
        ) : null}
      </span>
      {stateLabel ? <span className="sr-only">{stateLabel}</span> : null}
    </>
  );
  const trailing = (
    <Trailing
      aria-hidden="true"
      className={`h-4 w-4 flex-shrink-0 text-ink-400 ${
        expanded ? "rotate-180" : ""
      }`}
    />
  );

  return (
    <li>
      {done || (!href && !onSelect) ? (
        <div className={rowClass} data-testid={testId}>
          {content}
        </div>
      ) : href ? (
        <a
          href={href}
          target="_blank"
          rel="noopener noreferrer"
          className={actionClass}
          data-testid={testId}
        >
          {content}
          {trailing}
        </a>
      ) : (
        <button
          type="button"
          onClick={onSelect}
          aria-expanded={expanded}
          className={actionClass}
          data-testid={testId}
        >
          {content}
          {trailing}
        </button>
      )}
      {children}
    </li>
  );
}
