"use client";

import React, { useEffect, useId, useRef, useState } from "react";
import { Button, Progress } from "@nextui-org/react";
import { ArrowLeft, Camera, Upload, FileText, AlertCircle, CheckCircle2, FileUp, Cpu, Languages, Plus, Sparkles, X } from "lucide-react";
import { motion, AnimatePresence } from "framer-motion";
import {
    startMenuExtraction,
    uploadMenuPage,
    processMenuExtraction,
    getMenuExtractionJob,
    ExtractedMenu
} from "@/api/business";
import { useSimpleLocale, getTranslation } from "@/i18n/SimpleTranslationProvider";
import { errMessage, getApiErrorStatus, uploadErrorMessage } from "@/utils/apiError";
import { shrinkImage } from "@/lib/resizeImage";
import { btnSecondary, touchIconBtn } from "@/components/ui/buttonStyles";
import { PremiumPanel } from "../../premium";

interface PDFDigitizerProps {
    businessId: number;
    onExtracted: (menu: ExtractedMenu) => void;
    /** True while closing would lose something: files are chosen or being read. */
    onBusyChange?: (busy: boolean) => void;
}

interface PageImage {
    pageNumber: number;
    blob: Blob;
    mimeType: string;
}

type ProcessingStep = "idle" | "loading-pdf" | "converting" | "uploading" | "extracting" | "complete" | "error";

// F14: bound the input so a huge multi-page menu PDF can't freeze/OOM the tab
// (operators are often on tablets/phones). The dropzone copy already advertises
// "up to 12 pages", so 12 is the page cap; 15 MB covers a generous scanned menu.
// error_message on a failed job is a stable code from the extraction worker.
const JOB_ERROR_KEYS: Record<string, string> = {
    load_inputs_failed: "error.loadInputsFailed",
    provider_failed: "error.providerFailed",
    empty_result: "error.emptyResult",
    menu_too_large: "error.menuTooLarge",
    max_attempts_exceeded: "error.providerFailed",
};

const MAX_PDF_MB = 15;
// Photos are shrunk first; the server takes 10 MB per page.
const MAX_IMAGE_MB = 10;
const MENU_FILE_TYPES = new Set([
    "application/pdf",
    "image/png",
    "image/jpeg",
    "image/webp",
]);
const MAX_PAGES = 12;

type SelectedMenuFile = {
    id: number;
    name: string;
    type: string;
    size: number;
    bytes: ArrayBuffer | null;
    isReading: boolean;
    /** Object URL for the thumbnail of a photo. */
    preview: string | null;
};

const createPreview = (blob: Blob): string | null =>
    typeof URL.createObjectURL === "function" ? URL.createObjectURL(blob) : null;
const dropPreview = (file: SelectedMenuFile) => {
    if (file.preview) URL.revokeObjectURL(file.preview);
};

function isBrowserFileReadError(err: unknown): boolean {
    if (typeof err !== "object" || err === null) return false;
    const name =
        "name" in err && typeof (err as { name: unknown }).name === "string"
            ? (err as { name: string }).name
            : "";
    const message = err instanceof Error ? err.message : "";
    return (
        /^(NotFoundError|NotReadableError|SecurityError)$/i.test(name) ||
        /NotFoundError|NotReadableError/i.test(message)
    );
}

function readBlobBytes(file: Blob): Promise<ArrayBuffer> {
    if (typeof file.arrayBuffer === "function") {
        return file.arrayBuffer();
    }
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => {
            if (reader.result instanceof ArrayBuffer) {
                resolve(reader.result);
                return;
            }
            reject(new Error("Failed to read file"));
        };
        reader.onerror = () => {
            reject(reader.error ?? new Error("Failed to read file"));
        };
        reader.readAsArrayBuffer(file);
    });
}

export default function PDFDigitizer({
    businessId,
    onExtracted,
    onBusyChange,
}: PDFDigitizerProps) {
    // One PDF, or up to 12 photos in page order.
    const [files, setFiles] = useState<SelectedMenuFile[]>([]);
    const nextFileId = useRef(0);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const cameraInputRef = useRef<HTMLInputElement>(null);
    const titleId = useId();
    const hintId = useId();
    const isReadingFile = files.some((file) => file.isReading);
    const isReady = files.length > 0 && files.every((file) => file.bytes);
    const hasPhotos = files.length > 0 && files[0].type !== "application/pdf";
    const [step, setStep] = useState<ProcessingStep>("idle");
    const [progress, setProgress] = useState(0);
    const [error, setError] = useState<string | null>(null);
    const [isDragging, setIsDragging] = useState(false);
    const { locale } = useSimpleLocale();
    const t = (key: string, params?: Record<string, string | number>) => getTranslation(`aiMenuOnboarding.pdfDigitizer.${key}`, locale, params);

    // F13: own the poll interval in a ref so it can be torn down on unmount
    // (tab switch / modal close) instead of running for up to 5 minutes against
    // an unmounted component.
    const pollIntervalRef = useRef<ReturnType<typeof setInterval> | null>(null);
    const isMountedRef = useRef(false);
    const runGenerationRef = useRef(0);
    const latestFiles = useRef(files);
    latestFiles.current = files;

    const stopPolling = () => {
        if (pollIntervalRef.current) {
            clearInterval(pollIntervalRef.current);
            pollIntervalRef.current = null;
        }
    };

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            runGenerationRef.current += 1;
            stopPolling();
            latestFiles.current.forEach(dropPreview);
        };
    }, []);

    const isBusy = files.length > 0;
    useEffect(() => {
        onBusyChange?.(isBusy);
        return () => onBusyChange?.(false);
    }, [isBusy, onBusyChange]);

    const isRunActive = (runGeneration: number) =>
        isMountedRef.current && runGenerationRef.current === runGeneration;

    const updateFile = (id: number, change: Partial<SelectedMenuFile>) =>
        setFiles((current) =>
            current.map((file) => (file.id === id ? { ...file, ...change } : file)),
        );

    const removeFile = (id: number) => {
        setFiles((current) => {
            current.filter((file) => file.id === id).forEach(dropPreview);
            return current.filter((file) => file.id !== id);
        });
        setError(null);
    };

    const moveEarlier = (index: number) =>
        setFiles((current) => {
            const next = [...current];
            [next[index - 1], next[index]] = [next[index], next[index - 1]];
            return next;
        });

    // F14: reject what the server would refuse at selection time, before any
    // canvas rendering or upload happens.
    const problemWith = (candidate: File): string | null => {
        if (!MENU_FILE_TYPES.has(candidate.type)) return t("error.invalidFile") as string;
        const max = candidate.type === "application/pdf" ? MAX_PDF_MB : MAX_IMAGE_MB;
        return candidate.size > max * 1024 * 1024
            ? (t("error.fileTooLarge", { max }) as string)
            : null;
    };

    const readFile = async (candidate: File, id: number) => {
        let problem: string | null = null;
        try {
            const ready = await shrinkImage(candidate, MAX_IMAGE_MB * 1024 * 1024);
            if (!isMountedRef.current) return;
            problem = problemWith(ready);
            if (!problem) {
                // Cloud-staged File handles can throw NotFoundError if we defer
                // arrayBuffer() until Extract. Snapshot now, before marking ready.
                const bytes = (await readBlobBytes(ready)).slice(0);
                if (!isMountedRef.current || !latestFiles.current.some((f) => f.id === id)) return;
                updateFile(id, {
                    bytes,
                    type: ready.type,
                    isReading: false,
                    preview: ready.type === "application/pdf" ? null : createPreview(ready),
                });
                return;
            }
        } catch {
            if (!isMountedRef.current) return;
        }
        // An unreadable file keeps its name on screen, so it can be chosen again.
        if (problem) removeFile(id);
        else updateFile(id, { isReading: false });
        setError(problem ?? (t("error.fileUnreadable") as string));
    };

    const addFiles = (chosen: File[]) => {
        if (chosen.length === 0) return;
        setError(null);
        setStep("idle");
        const usable = chosen.filter(
            (file) => file.type === "application/pdf" || file.type.startsWith("image/"),
        );
        if (usable.length < chosen.length) setError(t("error.invalidFile") as string);
        if (usable.length === 0) return;

        // A PDF is a whole menu; photos are pages of one.
        const pdf = usable.find((file) => file.type === "application/pdf");
        if (pdf) {
            const problem = problemWith(pdf);
            if (problem) {
                setError(problem);
                return;
            }
        }
        const kept = pdf || !hasPhotos ? [] : files.filter((file) => file.bytes || file.isReading);
        files.filter((file) => !kept.includes(file)).forEach(dropPreview);
        const wanted = pdf ? [pdf] : usable;
        const added = wanted.slice(0, MAX_PAGES - kept.length);
        if (added.length < wanted.length) {
            setError(t("error.tooManyPhotos", { max: MAX_PAGES }) as string);
        }
        const rows = added.map((file) => ({
            id: (nextFileId.current += 1),
            name: file.name,
            type: file.type,
            size: file.size,
            bytes: null,
            isReading: true,
            preview: null,
        }));
        const next = [...kept, ...rows];
        latestFiles.current = next;
        setFiles(next);
        // One at a time: decoding several phone photos at once can run a phone
        // out of memory.
        void (async () => {
            for (let i = 0; i < added.length; i += 1) await readFile(added[i], rows[i].id);
        })();
    };

    const handleDrop = (e: React.DragEvent) => {
        e.preventDefault();
        setIsDragging(false);
        const dropped = Array.from(e.dataTransfer.files);
        if (dropped.length > 0) addFiles(dropped);
        else setError(t("error.invalidFile") as string);
    };

    const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
        // Copied first: clearing the input empties its own list.
        addFiles(Array.from(e.target.files ?? []));
        e.target.value = "";
    };

    const convertPdfToImages = async (
        pdfBytes: ArrayBuffer,
        runGeneration: number,
    ): Promise<PageImage[]> => {
        // Use the legacy build to avoid top-level await issues
        const pdfjsLib = await import("pdfjs-dist/legacy/build/pdf.mjs");
        if (!isRunActive(runGeneration)) return [];
        pdfjsLib.GlobalWorkerOptions.workerSrc = "/pdf/pdf.worker.min.mjs";

        const data = pdfBytes.slice(0);
        if (!isRunActive(runGeneration)) return [];
        const pdf = await pdfjsLib.getDocument({ data }).promise;
        if (!isRunActive(runGeneration)) return [];

        // F14: refuse over-long PDFs before rendering any pages — a 30-100 page
        // menu would render dozens of full-resolution canvases and stall the tab.
        if (pdf.numPages > MAX_PAGES) {
            throw new Error(t("error.tooManyPages", { max: MAX_PAGES }) as string);
        }

        const images: PageImage[] = [];

        for (let i = 1; i <= pdf.numPages; i++) {
            if (!isRunActive(runGeneration)) return images;
            setProgress(Math.round((i / pdf.numPages) * 30));
            const page = await pdf.getPage(i);
            if (!isRunActive(runGeneration)) return images;
            const scale = 2;
            const viewport = page.getViewport({ scale });
            const canvas = document.createElement("canvas");
            const context = canvas.getContext("2d")!;
            canvas.width = viewport.width;
            canvas.height = viewport.height;
            await page.render({ canvas, canvasContext: context, viewport }).promise;
            if (!isRunActive(runGeneration)) return images;
            const blob = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, "image/jpeg", 0.8));
            if (!isRunActive(runGeneration)) return images;
            if (blob) {
                images.push({ pageNumber: i, blob, mimeType: "image/jpeg" });
            }
        }
        return images;
    };

    const messageForProcessError = (err: unknown): string => {
        if (isBrowserFileReadError(err)) {
            return t("error.fileUnreadable") as string;
        }
        const raw = uploadErrorMessage(err, locale, errMessage(err) ?? "");
        if (/NotFoundError|NotReadableError/i.test(raw)) {
            return t("error.fileUnreadable") as string;
        }
        return raw || (t("error.processFileFailed") as string);
    };

    const processFile = async () => {
        if (!isReady) {
            setError(t("error.fileUnreadable") as string);
            return;
        }
        const runGeneration = runGenerationRef.current + 1;
        runGenerationRef.current = runGeneration;
        stopPolling();

        try {
            setStep("converting");
            setProgress(0);
            setError(null);

            let pageImages: PageImage[];

            setStep("loading-pdf");
            if (!hasPhotos) {
                pageImages = await convertPdfToImages(files[0].bytes as ArrayBuffer, runGeneration);
            } else {
                pageImages = files.map(({ bytes, type }, index) => ({
                    pageNumber: index + 1,
                    blob: new Blob([bytes as ArrayBuffer], { type }),
                    mimeType: type,
                }));
                setProgress(30);
            }
            if (!isRunActive(runGeneration)) return;

            setStep("uploading");
            const { job_id } = await startMenuExtraction(businessId);
            if (!isRunActive(runGeneration)) return;

            const totalPages = pageImages.length;
            for (let i = 0; i < totalPages; i++) {
                if (!isRunActive(runGeneration)) return;
                const img = pageImages[i];
                await uploadMenuPage(businessId, job_id, img.blob, img.pageNumber);
                if (!isRunActive(runGeneration)) return;
                const uploadProgress = 30 + Math.round(((i + 1) / totalPages) * 50);
                setProgress(uploadProgress);
            }

            if (!isRunActive(runGeneration)) return;
            setStep("extracting");
            setProgress(85);

            try {
                await processMenuExtraction(businessId, job_id);
            } catch {
                if (!isRunActive(runGeneration)) return;
                setStep("error");
                setError(t("error.startExtractionFailed") as string);
                return;
            }
            if (!isRunActive(runGeneration)) return;

            // 150 polls, 2 s apart: 5 minutes. The worker schedules its retries
            // inside this window (menuExtractionRetryWindow).
            let attempts = 0;
            const maxAttempts = 150;
            // Checks overlap when one is slow; only the first outcome counts.
            let settled = false;
            const settle = () => {
                settled = true;
                stopPolling();
            };

            // F13: stored in a ref so unmount cleanup (tab switch / modal close)
            // and the Cancel button can stop the poll. Any prior poll is cleared
            // first so we never run two loops at once.
            stopPolling();
            pollIntervalRef.current = setInterval(async () => {
                attempts++;
                try {
                    const job = await getMenuExtractionJob(businessId, job_id);
                    if (settled || !isRunActive(runGeneration)) return;
                    if (job.status === 'completed') {
                        settle();
                        setProgress(100);
                        setStep("complete");
                        if (job.extracted_menu) {
                            try {
                                const menu = JSON.parse(job.extracted_menu);
                                onExtracted(menu);
                            } catch (e) {
                                setError(t("error.parseExtractedMenu") as string);
                                setStep("error");
                            }
                        }
                    } else if (job.status === 'failed' && (!job.next_attempt_at || attempts >= maxAttempts)) {
                        settle();
                        setStep("error");
                        setError(t(JOB_ERROR_KEYS[job.error_message ?? ""] ?? "error.extractionFailed") as string);
                    } else {
                        setProgress(prev => Math.min(prev + 0.5, 98));
                    }
                } catch (e) {
                    if (settled || !isRunActive(runGeneration)) return;
                    console.error(e);
                    // The job is gone or this user may not read it: asking
                    // again cannot help. Anything else may be a short outage.
                    if ([401, 403, 404].includes(getApiErrorStatus(e) ?? 0)) {
                        settle();
                        setStep("error");
                        setError(t("error.extractionFailed") as string);
                    }
                } finally {
                    // Failed checks count too, or the progress never ends.
                    if (attempts >= maxAttempts && !settled && isRunActive(runGeneration)) {
                        settle();
                        setStep("error");
                        setError(t("error.timeout") as string);
                    }
                }
            }, 2000);

        } catch (err: unknown) {
            if (!isRunActive(runGeneration)) return;
            setStep("error");
            setError(messageForProcessError(err));
        }
    };

    const returnToReady = () => {
        runGenerationRef.current += 1;
        stopPolling();
        setStep("idle");
        setProgress(0);
        if (isReady) {
            setError(null);
        }
    };


    const stageKey = (
        {
            "loading-pdf": "loadingPdf",
            converting: "converting",
            uploading: "uploading",
            extracting: "extracting",
        } as Record<string, string>
    )[step];

    return (
        <div className="space-y-6">
            {/* The stage only: the percentage would be read out every second. */}
            <p role="status" className="sr-only">
                {stageKey ? t(`processing.${stageKey}`) : ""}
            </p>
            <AnimatePresence mode="wait">
                {step === "idle" && (
                    <motion.div
                        key="idle"
                        initial={{ opacity: 0, y: 10 }}
                        animate={{ opacity: 1, y: 0 }}
                        exit={{ opacity: 0, scale: 0.95 }}
                        className="space-y-6"
                    >
                        <div
                            className={`
                                group relative rounded-3xl border-3 border-dashed p-6 text-center transition-colors duration-300 focus-within:border-brand focus-within:ring-2 focus-within:ring-brand sm:p-12
                                ${isDragging
                                    ? "border-brand bg-brand/5"
                                    : "border-warm-200 bg-white/70 hover:border-brand/50 hover:bg-brand/[0.02]"
                                }
                            `}
                        >
                            <input
                                ref={fileInputRef}
                                type="file"
                                multiple
                                accept=".pdf,.png,.jpg,.jpeg,.webp,.heic,.heif"
                                aria-labelledby={titleId}
                                aria-describedby={hintId}
                                className="absolute inset-0 z-10 h-full w-full cursor-pointer opacity-0"
                                onChange={handleFileSelect}
                                // The field covers the whole area.
                                onDragOver={(e) => { e.preventDefault(); setIsDragging(true); }}
                                onDragLeave={() => setIsDragging(false)}
                                onDrop={handleDrop}
                            />

                            <motion.div
                                initial={{ opacity: 0, scale: 0.9 }}
                                animate={{ opacity: 1, scale: 1 }}
                            >
                                <motion.div
                                    className="flex flex-col items-center justify-center pt-5 pb-6 text-center"
                                    animate={isDragging ? { scale: 1.02 } : { scale: 1 }}
                                >
                                    <div className={`mb-4 rounded-2xl p-4 transition-colors duration-300 ${isDragging ? "bg-brand/10 text-brand" : "bg-warm-100 text-ink-500"}`}>
                                        <Upload className={`h-10 w-10 `} />
                                    </div>
                                    <p id={titleId} className="mb-2 font-title text-lg font-semibold tracking-0 text-ink-950">
                                        {t("dropzone.title")}
                                    </p>
                                    <p id={hintId} className="text-sm text-ink-600">
                                        {t("dropzone.subtitle", { max: MAX_PAGES })}
                                    </p>
                                </motion.div>
                            </motion.div>
                        </div>

                        {files.length > 0 && (
                            <ul className="space-y-2">
                                {files.map((file, index) => (
                                    <li
                                        key={file.id}
                                        className="flex items-center gap-3 rounded-2xl border border-warm-200 bg-white p-2 pl-3"
                                    >
                                        {file.preview ? (
                                            // eslint-disable-next-line @next/next/no-img-element
                                            <img
                                                src={file.preview}
                                                alt=""
                                                className="h-14 w-11 shrink-0 rounded-lg border border-warm-200 object-cover"
                                            />
                                        ) : (
                                            <span className="flex h-14 w-11 shrink-0 items-center justify-center rounded-lg bg-warm-100 text-ink-500">
                                                <FileText className="h-5 w-5" aria-hidden />
                                            </span>
                                        )}
                                        <div className="min-w-0 flex-1 text-sm">
                                            {hasPhotos && (
                                                <p className="font-medium text-ink-900">
                                                    {t("page", { number: index + 1 })}
                                                </p>
                                            )}
                                            <p className="truncate text-ink-600">{file.name}</p>
                                            {file.isReading && (
                                                <p className="text-ink-500">{t("readingFile")}</p>
                                            )}
                                        </div>
                                        {index > 0 && (
                                            <Button
                                                isIconOnly
                                                size="sm"
                                                variant="light"
                                                className={`${touchIconBtn} rounded-full text-ink-600`}
                                                aria-label={t("movePage", { number: index + 1 }) as string}
                                                onPress={() => moveEarlier(index)}
                                            >
                                                <ArrowLeft className="h-4 w-4 rotate-90" aria-hidden />
                                            </Button>
                                        )}
                                        <Button
                                            isIconOnly
                                            size="sm"
                                            variant="light"
                                            className={`${touchIconBtn} rounded-full text-ink-600`}
                                            aria-label={t("removeFile", { name: file.name }) as string}
                                            onPress={() => removeFile(file.id)}
                                        >
                                            <X className="h-4 w-4" aria-hidden />
                                        </Button>
                                    </li>
                                ))}
                            </ul>
                        )}

                        <div className="flex flex-wrap justify-center gap-2 empty:hidden">
                            {(files.length === 0 || (hasPhotos && files.length < MAX_PAGES)) && (
                                <button
                                    type="button"
                                    className={`${btnSecondary} hidden [@media(pointer:coarse)]:inline-flex`}
                                    onClick={() => cameraInputRef.current?.click()}
                                >
                                    <Camera className="h-4 w-4" aria-hidden />
                                    {t("takePhoto")}
                                </button>
                            )}
                            {hasPhotos && files.length < MAX_PAGES && (
                                <button
                                    type="button"
                                    className={btnSecondary}
                                    onClick={() => fileInputRef.current?.click()}
                                >
                                    <Plus className="h-4 w-4" aria-hidden />
                                    {t("addPage")}
                                </button>
                            )}
                        </div>
                        <input
                            ref={cameraInputRef}
                            type="file"
                            accept="image/*"
                            capture="environment"
                            hidden
                            onChange={handleFileSelect}
                        />

                        {/* Selection-time validation errors (invalid file, too large,
                            too many pages) stay on the dropzone — they never reach the
                            dedicated error step, so surface them here. */}
                        {error && (
                            <div role="alert" className="flex items-center justify-center gap-2 rounded-2xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm font-medium text-rose-700">
                                <AlertCircle className="h-4 w-4 flex-shrink-0" />
                                <span>{error}</span>
                            </div>
                        )}

                        {isReady && !isReadingFile && (
                            <motion.div
                                initial={{ opacity: 0, y: 10 }}
                                animate={{ opacity: 1, y: 0 }}
                                className="flex justify-center"
                            >
                                <Button
                                    size="lg"
                                    className="h-14 rounded-2xl bg-brand px-12 font-semibold text-white shadow-xl shadow-brand/20 transition-all duration-300 hover:bg-brand-dark hover:shadow-brand/40"
                                    onPress={processFile}
                                    startContent={<Sparkles className="h-5 w-5" />}
                                >
                                    {t("extractButton")}
                                </Button>
                            </motion.div>
                        )}
                    </motion.div>
                )}

                {(["loading-pdf", "converting", "uploading", "extracting"] as ProcessingStep[]).includes(step) && (
                    <motion.div
                        key="processing"
                        initial={{ opacity: 0, scale: 0.95 }}
                        animate={{ opacity: 1, scale: 1 }}
                        exit={{ opacity: 0, y: -20 }}
                        className="w-full"
                    >
                        <PremiumPanel className="overflow-hidden" withTexture>
                            {/* Scanning beam effect during extraction */}
                            {step === "extracting" && (
                                <motion.div
                                    aria-hidden
                                    className="absolute inset-x-0 z-20 h-1 bg-brand/50 motion-reduce:hidden"
                                    animate={{ top: ["0%", "100%", "0%"] }}
                                    transition={{ duration: 3, repeat: Infinity, ease: "linear" }}
                                />
                            )}

                            <div className="p-10">
                                <div className="flex flex-col items-center gap-6 mb-8 text-center">
                                    <div className="flex h-16 w-16 items-center justify-center rounded-2xl border border-warm-200 bg-white text-brand shadow-xl">
                                        {step === "loading-pdf" && <FileText className="h-8 w-8 motion-safe:animate-pulse" />}
                                        {step === "converting" && <Languages className="h-8 w-8 motion-safe:animate-bounce" />}
                                        {step === "uploading" && <FileUp className="h-8 w-8" />}
                                        {step === "extracting" && <Cpu className="h-8 w-8 motion-safe:animate-spin [animation-duration:4s]" />}
                                    </div>

                                    <div>
                                        <p className="mb-2 font-title text-2xl font-semibold tracking-0 text-ink-950">
                                            {t(`processing.${stageKey}`)}
                                        </p>
                                        <p className="mx-auto max-w-sm leading-relaxed text-ink-600">
                                            {step === "extracting"
                                                ? (progress > 90 ? t("processing.finalizing") : t("processing.extractingSubtitle"))
                                                : t("processing.waiting")}
                                        </p>
                                    </div>
                                </div>

                                <div className="max-w-md mx-auto space-y-2">
                                    <div className="flex justify-between text-sm font-semibold text-brand-dark mb-1">
                                        <span>{t("processing.progressLabel")}</span>
                                        <span>{Math.round(progress)}%</span>
                                    </div>
                                    <Progress
                                        value={progress}
                                        aria-label={t("processing.progressLabel") as string}
                                        size="md"
                                        classNames={{
                                            indicator: "bg-brand shadow-brand/20",
                                            track: "bg-warm-100"
                                        }}
                                    />
                                    <div className="flex justify-center pt-2">
                                        <Button
                                            size="sm"
                                            variant="light"
                                            className="min-h-11 text-sm font-medium text-ink-600 hover:bg-brand/10 hover:text-brand"
                                            onPress={returnToReady}
                                        >
                                            {t("processing.cancel") as string}
                                        </Button>
                                    </div>
                                </div>
                            </div>
                        </PremiumPanel>
                    </motion.div>
                )}

                {step === "error" && (
                    <motion.div
                        key="error"
                        initial={{ opacity: 0, x: -10 }}
                        animate={{ opacity: 1, x: 0 }}
                        role="alert"
                        className="w-full"
                    >
                        <PremiumPanel tone="urgent" className="p-8" withTexture>
                                <div className="flex flex-col items-center text-center gap-4">
                                    <div className="flex h-16 w-16 items-center justify-center rounded-2xl border border-rose-200 bg-rose-50 text-rose-600">
                                        <AlertCircle className="h-8 w-8" />
                                    </div>
                                    <div>
                                        <p className="mb-1 font-title text-xl font-semibold tracking-0 text-rose-700">
                                            {t("error.title")}
                                        </p>
                                        <p className="mx-auto max-w-sm text-ink-600">{error}</p>
                                    </div>
                                    <Button
                                        className="mt-2 border border-rose-200 bg-white font-semibold text-rose-700 shadow-sm hover:bg-rose-50"
                                        onPress={returnToReady}
                                    >
                                        {t("error.tryAgain")}
                                    </Button>
                                </div>
                        </PremiumPanel>
                    </motion.div>
                )}

                {step === "complete" && (
                    <motion.div
                        key="complete"
                        initial={{ opacity: 0, scale: 0.9 }}
                        animate={{ opacity: 1, scale: 1 }}
                        className="w-full"
                    >
                        <PremiumPanel className="overflow-hidden p-8" withTexture>
                                <div className="flex flex-col items-center text-center gap-4">
                                    <motion.div
                                        initial={{ scale: 0 }}
                                        animate={{ scale: 1 }}
                                        transition={{ type: "spring", damping: 12 }}
                                        className="mx-auto mb-6 flex h-20 w-20 items-center justify-center rounded-2xl border border-emerald-200 bg-emerald-50 text-emerald-700"
                                    >
                                        <CheckCircle2 className="h-12 w-12" />
                                    </motion.div>
                                    <div>
                                        <p className="mb-1 font-title text-xl font-semibold tracking-0 text-emerald-700">
                                            {t("success.title")}
                                        </p>
                                        <p className="text-ink-600">{t("success.subtitle")}</p>
                                    </div>
                                </div>
                        </PremiumPanel>
                    </motion.div>
                )}
            </AnimatePresence>
        </div>
    );
}
