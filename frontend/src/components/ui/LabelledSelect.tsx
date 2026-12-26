"use client";

import React, { useId } from "react";
import { Select, type SelectProps } from "@nextui-org/react";
import { keepSelection } from "./keepSelection";

/**
 * A Select whose label sits inside the trigger. NextUI names the trigger
 * "value, label" while the screen shows the label first, so the visible text is
 * not part of the name (WCAG 2.5.3). Pointing aria-labelledby at the trigger
 * itself names it by its own content: label, then value or placeholder.
 *
 * NextUI also renders the label inside the trigger for labelPlacement="outside"
 * once there is a placeholder or a description. Without either, the label
 * really is outside: use a plain Select there, its name is already right.
 */
export function LabelledSelect<T extends object>({
  label,
  children,
  ...props
}: Omit<SelectProps<T>, "id" | "aria-label" | "aria-labelledby"> & {
  label: NonNullable<React.ReactNode>;
}) {
  const id = useId();
  return (
    // The trailing space keeps the last word of the label apart from the first
    // word of the value: they are adjacent elements without text in between.
    <Select
      {...keepSelection(props)}
      label={typeof label === "string" ? `${label} ` : <>{label} </>}
      id={id}
      aria-labelledby={id}
    >
      {children}
    </Select>
  );
}
