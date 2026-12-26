"use client";

import React, { useEffect, useState } from "react";
import { ClipboardList, FileText, Sparkles } from "lucide-react";
import { motion } from "framer-motion";
import PDFDigitizer from "./PDFDigitizer";
import AIWizard from "./AIWizard";
import PasteList from "./PasteList";
import MenuReviewEditor from "./MenuReviewEditor";
import ConfirmationModal from "../../modals/ConfirmationModal";
import { useBackToClose } from "../../modals/useBackToClose";
import { btnSecondary } from "@/components/ui/buttonStyles";
import { useInstance } from "@/hooks/useInstance";
import { ExtractedMenu, GeneratedMenu } from "@/api/business";
import { useSimpleLocale, getTranslation } from "@/i18n/SimpleTranslationProvider";

type Source = "pdf" | "wizard" | "paste";

interface AIMenuOnboardingProps {
    businessId: number;
    currency: string;
    onImportComplete: () => void;
    initialTab?: Source;
    venueName?: string;
    /** What the menu holds already; an import is added to it. */
    currentCategories?: { name: string; items?: { name: string }[] }[];
    /** L3-3: true while sanitization review owns Esc (parent must not dismiss). */
    onBlockingOverlayChange?: (blocking: boolean) => void;
    /** True while closing would lose an import: one is running or under review. */
    onUnsavedWorkChange?: (unsaved: boolean) => void;
}

export default function AIMenuOnboarding({
    businessId,
    currency,
    onImportComplete,
    initialTab = "pdf",
    venueName = "",
    currentCategories,
    onBlockingOverlayChange,
    onUnsavedWorkChange,
}: AIMenuOnboardingProps) {
    const [chosenTab, setChosenTab] = useState<Source>(initialTab);
    // A menu waits under the tool that made it, so a scan that ends while
    // another tool is in use does not replace what is on screen.
    const [results, setResults] = useState<Partial<Record<Source, ExtractedMenu>>>({});
    // Scanning and describing need an LLM provider; a list does not.
    const aiOff = useInstance().isOff("ai");
    const selectedTab = aiOff ? "paste" : chosenTab;
    // A tool stays mounted once it was opened: its answers or photos are still
    // there after a look at another one.
    const [visited, setVisited] = useState<Source[]>([initialTab]);
    const [isScanBusy, setIsScanBusy] = useState(false);
    const [isWizardBusy, setIsWizardBusy] = useState(false);
    const [listText, setListText] = useState("");
    const [confirmingBack, setConfirmingBack] = useState(false);
    // Back on the question means "keep working".
    useBackToClose(confirmingBack, () => setConfirmingBack(false));
    const { locale } = useSimpleLocale();
    const t = (key: string, params?: Record<string, string | number>) => getTranslation(`aiMenuOnboarding.${key}`, locale, params);

    const copy = (key: string) =>
        getTranslation(
            `businessDashboard.dashboard.menuBuilder.aiOnboarding.${key}`,
            locale,
        ) as string;

    const openTab = (tab: Source) => {
        setChosenTab(tab);
        setVisited((tabs) => (tabs.includes(tab) ? tabs : [...tabs, tab]));
    };
    useEffect(() => {
        openTab(initialTab);
    }, [initialTab]);

    const extractedMenu = results[selectedTab];
    const waiting = (Object.keys(results) as Source[]).find((source) => source !== selectedTab);
    const hasUnsavedWork =
        Object.keys(results).length > 0 || isScanBusy || isWizardBusy || listText.trim() !== "";
    useEffect(() => {
        onUnsavedWorkChange?.(hasUnsavedWork);
        return () => onUnsavedWorkChange?.(false);
    }, [hasUnsavedWork, onUnsavedWorkChange]);

    const addResult = (source: Source, menu: ExtractedMenu) =>
        setResults((current) => ({ ...current, [source]: menu }));
    const dropResult = () =>
        setResults(({ [selectedTab]: _reviewed, ...others }) => others);

    const handleGeneratedMenu = (generatedMenu: GeneratedMenu) => {
        const menu: ExtractedMenu = {
            restaurant_name: t("generatedMenuName") as string,
            currency: generatedMenu.currency || "$",
            categories: generatedMenu.categories.map((cat) => ({
                name: cat.name,
                items: cat.items.map((item) => ({
                    name: item.name,
                    // Two decimals, so 1.125 is not taken for a printed 1,125.
                    price: item.price.toFixed(2),
                    description: item.description,
                    category: cat.name,
                    allergens: item.allergens || [],
                    dietary_tags: item.dietary_tags || [],
                    add_ons: item.options?.map((opt) => ({
                        name: opt.name,
                        price: opt.price_change.toFixed(2),
                    })) || [],
                    image_url: item.image,
                })),
            })),
        };
        addResult("wizard", menu);
    };

    const handleImport = () => {
        dropResult();
        setListText("");
        onImportComplete();
    };

    const handleCancel = () => {
        setConfirmingBack(false);
        dropResult();
    };

    const review = extractedMenu ? (
            <motion.div
                key={selectedTab}
                initial={{ opacity: 0, y: 20 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -20 }}
                transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
            >
                <MenuReviewEditor
                    businessId={businessId}
                    extractedMenu={extractedMenu}
                    currency={currency}
                    onImport={handleImport}
                    // The list is still there to go back to; a scan is not.
                    onCancel={(edited) =>
                        edited || selectedTab !== "paste"
                            ? setConfirmingBack(true)
                            : handleCancel()
                    }
                    currentCategories={currentCategories}
                    onSanitizationBlockingChange={onBlockingOverlayChange}
                />
                <ConfirmationModal
                    isOpen={confirmingBack}
                    onOpenChange={() => setConfirmingBack(false)}
                    onConfirm={handleCancel}
                    title={copy("discardTitle")}
                    description={copy("discardBack")}
                    confirmLabel={copy("discardConfirm")}
                    cancelLabel={copy("discardKeep")}
                    isDanger
                />
            </motion.div>
    ) : null;

    const tabs = [
        {
            key: "pdf" as const,
            icon: FileText,
            label: t("tabs.pdfUpload") as string,
        },
        {
            key: "wizard" as const,
            icon: Sparkles,
            label: t("tabs.aiWizard") as string,
        },
        {
            key: "paste" as const,
            icon: ClipboardList,
            label: t("tabs.pasteList") as string,
        },
    ];

    // The tool that made a menu starts over after its review; the others keep
    // their answers and photos while they are hidden.
    const isShown = (source: Source) =>
        !results[source] && (visited.includes(source) || source === selectedTab);

    return (
        <>
        {review}
        <div className="space-y-4 sm:space-y-6" hidden={review !== null}>
            {waiting ? (
                <p role="status">
                    <button type="button" className={btnSecondary} onClick={() => openTab(waiting)}>
                        {t("pdfDigitizer.success.title")}
                    </button>
                </p>
            ) : null}
            {aiOff ? null : (
                <div
                    role="group"
                    aria-label={t("tabs.label") as string}
                    className="grid grid-cols-3 gap-1.5 rounded-2xl border border-warm-200 bg-white p-1.5"
                >
                    {tabs.map(({ key, icon: Icon, label }) => {
                        const isSelected = selectedTab === key;
                        return (
                            <button
                                key={key}
                                type="button"
                                aria-pressed={isSelected}
                                onClick={() => openTab(key)}
                                className={`flex min-h-11 items-center justify-center gap-2 rounded-xl px-2 py-2 text-sm font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand ${
                                    isSelected
                                        ? "bg-brand text-white"
                                        : "text-ink-600 hover:bg-warm-50 hover:text-ink-950"
                                }`}
                            >
                                <Icon className="h-4 w-4 shrink-0" aria-hidden />
                                <span className="hidden sm:inline">{label}</span>
                                <span className="sm:hidden">{t(`tabs.mobile.${key}`)}</span>
                            </button>
                        );
                    })}
                </div>
            )}

            {!aiOff && isShown("pdf") ? (
                <div hidden={selectedTab !== "pdf"}>
                    <PDFDigitizer
                        businessId={businessId}
                        onExtracted={(menu) => addResult("pdf", menu)}
                        onBusyChange={setIsScanBusy}
                    />
                </div>
            ) : null}
            {!aiOff && isShown("wizard") ? (
                <div hidden={selectedTab !== "wizard"}>
                    <AIWizard
                        businessId={businessId}
                        onMenuGenerated={handleGeneratedMenu}
                        onBusyChange={setIsWizardBusy}
                    />
                </div>
            ) : null}
            {selectedTab === "paste" ? (
                <PasteList
                    text={listText}
                    onTextChange={setListText}
                    venueName={venueName}
                    currency={currency}
                    onReview={(menu) => addResult("paste", menu)}
                />
            ) : null}
        </div>
        </>
    );
}
