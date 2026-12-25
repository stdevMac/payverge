"use client";

import dynamic from "next/dynamic";
import { Spinner } from "@nextui-org/react";

/**
 * In the browser only. Signed out, the page leaves for the sign-in while the
 * server would still be rendering it, which React reports as an error.
 */
export default dynamic(() => import("./StaffHomeClient"), {
  ssr: false,
  loading: () => (
    <div className="flex min-h-[60vh] items-center justify-center">
      <Spinner />
    </div>
  ),
});
