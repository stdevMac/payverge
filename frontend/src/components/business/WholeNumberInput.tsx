"use client";

import React, { useRef, useState } from "react";
import { Input, type InputProps } from "@nextui-org/react";
import { parseIntegerInput } from "./reservationSettingsParsers";

type WholeNumberInputProps = Omit<
  InputProps,
  "type" | "inputMode" | "value" | "onChange" | "onValueChange" | "min" | "max"
> & {
  value: number;
  onValueChange: (value: number) => void;
  /** What an empty field stands for; without it, the number it had before. */
  emptyValue?: number;
};

/**
 * A count such as minutes or guests, where "1.440" and "1,440" are both 1440.
 * It is a text field that shows what is typed until it is left: writing the
 * number read so far back into the field after "1.4" turned "1.440" into 140.
 */
export function WholeNumberInput({
  value,
  onValueChange,
  emptyValue,
  onBlur,
  ...props
}: WholeNumberInputProps) {
  const [text, setText] = useState<string | null>(null);
  const before = useRef(value);

  return (
    <Input
      {...props}
      type="text"
      inputMode="numeric"
      value={text ?? String(value)}
      onValueChange={(typed) => {
        if (text === null) before.current = value;
        setText(typed);
        const empty = emptyValue ?? before.current;
        // None of these can be negative.
        onValueChange(
          typed.includes("-") ? empty : parseIntegerInput(typed, empty),
        );
      }}
      onBlur={(event) => {
        setText(null);
        onBlur?.(event);
      }}
    />
  );
}
