"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { ArrowRight, ExternalLink } from "lucide-react";
import { getBusinessTables } from "@/api/business";
import { btnPrimaryCompact } from "@/components/ui/buttonStyles";

interface MenuNextStepProps {
    tString: (key: string, params?: Record<string, string | number>) => string;
    businessId: number;
    businessName?: string;
    dishCount: number;
    /** Reading the tables needs tables:read. */
    canReadTables: boolean;
}

/**
 * One line that carries a new venue from its menu to its tables, and from
 * there to the page its guests see.
 */
export function MenuNextStep({
    tString,
    businessId,
    businessName,
    dishCount,
    canReadTables,
}: MenuNextStepProps) {
    // Null while unknown; a failed request stays unknown and offers nothing.
    const [tableCodes, setTableCodes] = useState<string[] | null>(null);
    const hasDishes = dishCount > 0;
    useEffect(() => {
        if (!hasDishes || !canReadTables) return;
        const controller = new AbortController();
        getBusinessTables(businessId, controller.signal)
            .then(({ tables }) => {
                if (controller.signal.aborted) return;
                setTableCodes(
                    (tables ?? [])
                        .filter((table) => table.is_active !== false)
                        .map((table) => table.table_code),
                );
            })
            .catch(() => undefined);
        return () => controller.abort();
    }, [businessId, canReadTables, hasDishes]);

    if (!hasDishes) {
        return businessName ? (
            <p className="text-base font-medium text-ink-800" data-testid="menu-next-step">
                {tString("firstValue.ready", { name: businessName })}
            </p>
        ) : null;
    }
    if (tableCodes === null) return null;

    const guestCode = tableCodes.find(Boolean);
    return (
        <div
            className="flex flex-col items-start gap-3 rounded-2xl border border-brand/15 bg-brand/5 px-4 py-3 text-sm text-ink-700 sm:flex-row sm:items-center sm:justify-between"
            data-testid="menu-next-step"
        >
            {guestCode ? (
                <>
                    <p>{tString("firstValue.livePage")}</p>
                    <a
                        href={`/t/${encodeURIComponent(guestCode)}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        className={`${btnPrimaryCompact} shrink-0`}
                    >
                        {tString("firstValue.seeAsGuest")}
                        <ExternalLink className="h-3.5 w-3.5" aria-hidden />
                    </a>
                </>
            ) : (
                <>
                    <p>
                        {dishCount === 1
                            ? tString("firstValue.oneDish")
                            : tString("firstValue.dishes", { count: dishCount })}
                    </p>
                    <Link href="?tab=tables" className={`${btnPrimaryCompact} shrink-0`}>
                        {tString("firstValue.setUpTables")}
                        <ArrowRight className="h-3.5 w-3.5" aria-hidden />
                    </Link>
                </>
            )}
        </div>
    );
}
