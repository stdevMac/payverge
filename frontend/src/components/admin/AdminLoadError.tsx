"use client";

import React from "react";
import { Button } from "@nextui-org/react";

/** Table placeholder for a failed load, so an outage never reads as "empty". */
export default function AdminLoadError({
  noun,
  onRetry,
}: {
  noun: string;
  onRetry: () => void;
}) {
  return (
    <div role="alert" className="flex flex-col items-center gap-3">
      <p className="text-sm text-danger">
        Could not load {noun}. The server did not answer the request.
      </p>
      <Button size="sm" variant="bordered" onPress={onRetry}>
        Retry
      </Button>
    </div>
  );
}
