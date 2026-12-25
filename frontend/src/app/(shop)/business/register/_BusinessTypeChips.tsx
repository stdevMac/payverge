"use client";

import type { Ref } from "react";
import { BUSINESS_TYPE_OPTIONS } from "@/lib/geoDefaults";

export function BusinessTypeChips({
  label,
  value,
  onChange,
  error,
  optionLabel,
  firstRef,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  error?: string;
  optionLabel: (labelKey: string) => string;
  firstRef: Ref<HTMLInputElement>;
}) {
  return (
    <fieldset
      aria-describedby={error ? "register-type-error" : undefined}
      className="min-w-0"
    >
      <legend className="mb-2 text-sm font-medium text-ink-800">{label}</legend>
      <div className="flex flex-wrap gap-2">
        {BUSINESS_TYPE_OPTIONS.map((option, index) => (
          <label key={option.value} className="relative cursor-pointer">
            <input
              ref={index === 0 ? firstRef : undefined}
              type="radio"
              name="business_type"
              value={option.value}
              checked={value === option.value}
              onChange={() => onChange(option.value)}
              required
              className="peer sr-only"
            />
            <span
              className={`inline-flex min-h-11 items-center rounded-full border bg-white px-4 text-sm font-medium text-ink-700 transition-colors hover:bg-warm-100 peer-checked:border-brand peer-checked:bg-brand peer-checked:text-white peer-focus-visible:ring-2 peer-focus-visible:ring-brand peer-focus-visible:ring-offset-2 peer-disabled:opacity-60 motion-reduce:transition-none ${
                error ? "border-rose-400" : "border-warm-300"
              }`}
            >
              {optionLabel(option.labelKey)}
            </span>
          </label>
        ))}
      </div>
      {error && (
        <p id="register-type-error" className="mt-2 text-sm text-rose-700">
          {error}
        </p>
      )}
    </fieldset>
  );
}
