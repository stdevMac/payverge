import React, { type ReactNode } from "react";
import { Chip } from "@nextui-org/react";
import { X } from "lucide-react";

/** A chip with a remove button. NextUI's own one is always named in English. */
export function RemovableChip({
  children,
  className,
  removeLabel,
  onRemove,
}: {
  children: ReactNode;
  className?: string;
  removeLabel: string;
  onRemove: () => void;
}) {
  return (
    <Chip
      size="sm"
      variant="flat"
      className={className}
      endContent={
        <button
          type="button"
          aria-label={removeLabel}
          onClick={onRemove}
          className="-mr-0.5 ml-0.5 inline-flex h-6 w-6 items-center justify-center rounded-full opacity-70 hover:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current"
        >
          <X className="h-3 w-3" aria-hidden />
        </button>
      }
    >
      {children}
    </Chip>
  );
}
