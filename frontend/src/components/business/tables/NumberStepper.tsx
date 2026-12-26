"use client";

import React, { useState } from "react";
import { Minus, Plus } from "lucide-react";
import { parseIntegerInput } from "../reservationSettingsParsers";

interface NumberStepperProps {
  id: string;
  value: number;
  /** Every valid number, also while typing. */
  onChange: (value: number) => void;
  /** A finished edit: a button press, Enter, or leaving the field. */
  onCommit?: (value: number) => void;
  min?: number;
  max: number;
  label: string;
  decreaseLabel: string;
  increaseLabel: string;
  className?: string;
}

const stepButton =
  "inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-warm-300 bg-white text-ink-700 transition-colors hover:bg-warm-100 disabled:cursor-not-allowed disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand";

/**
 * A number with less / more buttons that can also be typed. A text field, as a
 * number field reads "1.440" as 1.44.
 */
export default function NumberStepper({
  id,
  value,
  onChange,
  onCommit,
  min = 1,
  max,
  label,
  decreaseLabel,
  increaseLabel,
  className = "",
}: NumberStepperProps) {
  // What is being typed, so the field can be empty for a moment.
  const [draft, setDraft] = useState<string | null>(null);
  const clamp = (n: number) => Math.min(max, Math.max(min, Math.trunc(n)));

  const step = (by: number) => {
    const next = clamp(value + by);
    setDraft(null);
    onChange(next);
    onCommit?.(next);
  };

  const commitDraft = () => {
    if (draft === null) return;
    setDraft(null);
    onCommit?.(value);
  };

  return (
    <div className={`flex items-center gap-2 ${className}`.trim()}>
      <button
        type="button"
        onClick={() => step(-1)}
        disabled={value <= min}
        aria-label={decreaseLabel}
        className={stepButton}
      >
        <Minus className="h-4 w-4" aria-hidden />
      </button>
      <input
        id={id}
        type="text"
        role="spinbutton"
        inputMode="numeric"
        autoComplete="off"
        aria-valuemin={min}
        aria-valuemax={max}
        aria-valuenow={value}
        value={draft ?? value}
        aria-label={label}
        onFocus={(e) => e.target.select()}
        onChange={(e) => {
          setDraft(e.target.value);
          const typed = parseIntegerInput(e.target.value, Number.NaN);
          if (Number.isFinite(typed)) onChange(clamp(typed));
        }}
        onBlur={commitDraft}
        onKeyDown={(e) => {
          if (e.key === "Enter") commitDraft();
          if (e.key === "ArrowUp" || e.key === "ArrowDown") {
            e.preventDefault();
            const next = clamp(value + (e.key === "ArrowUp" ? 1 : -1));
            setDraft(String(next));
            onChange(next);
          }
        }}
        className="h-11 w-20 rounded-lg border border-warm-300 bg-white text-center text-base font-medium tabular-nums text-ink-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
      />
      <button
        type="button"
        onClick={() => step(1)}
        disabled={value >= max}
        aria-label={increaseLabel}
        className={stepButton}
      >
        <Plus className="h-4 w-4" aria-hidden />
      </button>
    </div>
  );
}
