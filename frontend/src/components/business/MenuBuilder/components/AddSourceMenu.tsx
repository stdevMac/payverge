import React from "react";
import {
    Button,
    Dropdown,
    DropdownItem,
    DropdownMenu,
    DropdownTrigger,
} from "@nextui-org/react";
import { ClipboardList, FileText, Plus, Sparkles, Upload } from "lucide-react";
import { btnPrimaryNextUI, btnSecondaryNextUI } from "@/components/ui/buttonStyles";
import { useInstance } from "@/hooks/useInstance";

interface AddSourceMenuProps {
    tString: (key: string) => string;
    onAddCategory: () => void;
    onAIWizard: () => void;
    onPDFImport: () => void;
    /** Pasting a list works without AI. */
    onPasteList?: () => void;
    /** Adding a category needs menu:categories. */
    canAddCategory?: boolean;
    /** Both import paths write the whole menu (menu:write). */
    canImport?: boolean;
    /** False while something else on the page is the next thing to do. */
    isPrimary?: boolean;
}

/**
 * Two side-by-side affordances split by frequency-of-use:
 *  - Primary "+ Add category" — the daily action the operator does most.
 *  - Secondary "Import" dropdown — bulk operations (PDF scan, AI
 *    generation, a pasted list) that get used during onboarding or rare overhauls.
 *
 * Replaces the single "+ Add" dropdown which forced operators to click
 * before they knew what they could even do.
 */
export function AddSourceMenu({
    tString,
    onAddCategory,
    onAIWizard,
    onPDFImport,
    onPasteList,
    canAddCategory = true,
    canImport = true,
    isPrimary = true,
}: AddSourceMenuProps) {
    // The AI wizard and the scan need an LLM provider; a pasted list does not.
    const aiOff = useInstance().isOff("ai");
    const sources = [
        {
            key: "pdf",
            onPress: onPDFImport,
            icon: <FileText className="w-4 h-4 text-ink-600" />,
            label: tString("add.fromPdf"),
            description: tString("add.fromPdfDescription"),
        },
        {
            key: "wizard",
            onPress: onAIWizard,
            icon: <Sparkles className="w-4 h-4 text-brand" />,
            label: tString("add.withAI"),
            description: tString("add.withAIDescription"),
        },
        ...(onPasteList
            ? [
                  {
                      key: "paste",
                      onPress: onPasteList,
                      icon: <ClipboardList className="w-4 h-4 text-ink-600" />,
                      label: tString("add.fromList"),
                      description: tString("add.fromListDescription"),
                  },
              ]
            : []),
    ];
    return (
        <div className="flex flex-wrap items-center justify-end gap-1.5">
            {canImport && aiOff && onPasteList ? (
                // One way in needs no menu.
                <Button
                    variant="bordered"
                    radius="full"
                    onPress={onPasteList}
                    className={btnSecondaryNextUI}
                    startContent={<ClipboardList className="h-4 w-4" aria-hidden />}
                    data-testid="menu-paste-list"
                >
                    {tString("add.fromList")}
                </Button>
            ) : null}
            {aiOff || !canImport ? null : (
                <Dropdown placement="bottom-end" offset={6}>
                    <DropdownTrigger>
                        <Button
                            variant="bordered"
                            radius="full"
                            className={btnSecondaryNextUI}
                            startContent={<Upload className="w-4 h-4" />}
                            aria-label={tString("add.importAriaLabel")}
                            data-testid="menu-import-trigger"
                        >
                            {tString("add.importLabel")}
                        </Button>
                    </DropdownTrigger>
                    <DropdownMenu
                        aria-label={tString("add.importAriaLabel")}
                        variant="flat"
                        className="min-w-[260px]"
                    >
                        {sources.map((source) => (
                            <DropdownItem
                                key={source.key}
                                onPress={source.onPress}
                                startContent={source.icon}
                                description={source.description}
                                data-testid={`menu-import-${source.key}`}
                            >
                                {source.label}
                            </DropdownItem>
                        ))}
                    </DropdownMenu>
                </Dropdown>
            )}

            {canAddCategory ? (
                <Button
                    radius="full"
                    variant={isPrimary ? "solid" : "bordered"}
                    onPress={onAddCategory}
                    aria-label={tString("add.ariaLabel")}
                    className={isPrimary ? btnPrimaryNextUI : btnSecondaryNextUI}
                    startContent={<Plus className="w-4 h-4" />}
                >
                    {tString("add.label")}
                </Button>
            ) : null}
        </div>
    );
}
