import type { SelectProps } from "@nextui-org/react";

/**
 * NextUI empties a single-choice Select when the chosen option is picked again
 * or Escape closes the list. Leaves those empty events out, so the choice
 * stays. `disallowEmptySelection` keeps it too, but then picking the chosen
 * option again leaves the list open.
 */
export function keepSelection<
  P extends Pick<
    SelectProps,
    "selectionMode" | "onChange" | "onSelectionChange"
  >,
>(props: P): P {
  if (props.selectionMode === "multiple") return props;
  const { onChange, onSelectionChange } = props;
  return {
    ...props,
    onChange: onChange && ((e) => e.target.value !== "" && onChange(e)),
    onSelectionChange:
      onSelectionChange &&
      ((keys) =>
        (keys === "all" || keys.size !== 0) && onSelectionChange(keys)),
  };
}
