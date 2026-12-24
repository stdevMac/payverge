import React, { useEffect, useState } from "react";
import {
    Button,
    Modal,
    ModalBody,
    ModalContent,
    ModalFooter,
    ModalHeader,
} from "@nextui-org/react";
import AIMenuOnboarding from "../AIMenuOnboarding";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
import { useDialogInitialFocus } from "@/hooks/useDialogInitialFocus";
import { useModalOpenKey } from "@/hooks/useModalOpenKey";
import { useBackToClose } from "../../modals/useBackToClose";

interface AIMenuOnboardingModalProps {
    tString: (key: string) => string;
    isOpen: boolean;
    onClose: () => void;
    businessId: number;
    currency: string;
    onImportComplete: () => void;
    initialTab: "pdf" | "wizard" | "paste";
    venueName?: string;
    /** What the menu holds already; an import is added to it. */
    currentCategories?: { name: string }[];
}

export function AIMenuOnboardingModal({
    tString,
    isOpen,
    onClose,
    businessId,
    currency,
    onImportComplete,
    initialTab,
    venueName,
    currentCategories,
}: AIMenuOnboardingModalProps) {
    // L3-3: while sanitization review is up, Esc must not close this modal.
    const [allowDismiss, setAllowDismiss] = useState(true);
    // Kept apart from the flag above: when the sanitization review closes, the
    // menu under it is still unsaved.
    const [hasUnsavedWork, setHasUnsavedWork] = useState(false);
    const [confirmingDiscard, setConfirmingDiscard] = useState(false);
    // The import can finish, and close the window, under the question.
    useEffect(() => {
        if (!isOpen || !hasUnsavedWork) setConfirmingDiscard(false);
    }, [isOpen, hasUnsavedWork]);
    const canDismiss = allowDismiss && !hasUnsavedWork;
    // L3-13: remount body when reopened during exit fade so state cannot leak.
    const openKey = useModalOpenKey(isOpen);
    const dialogRef = useDialogInitialFocus(isOpen);
    // On phones the banner covers the wizard's bottom buttons.
    useSuppressCookieBanner(isOpen);

    const requestClose = () =>
        hasUnsavedWork ? setConfirmingDiscard(true) : onClose();
    useBackToClose(isOpen, () => {
        // Back on the question means "keep working".
        if (confirmingDiscard) setConfirmingDiscard(false);
        else if (allowDismiss) requestClose();
    });

    return (
        <>
        <Modal
            ref={dialogRef}
            isOpen={isOpen}
            onClose={requestClose}
            size="4xl"
            scrollBehavior="inside"
            backdrop="blur"
            isDismissable={canDismiss}
            isKeyboardDismissDisabled={!canDismiss}
            classNames={{
                base: "bg-warm-50 max-h-[92vh]",
                header: "border-b border-warm-200/60",
            }}
            data-testid="ai-menu-onboarding-modal"
        >
            <ModalContent key={openKey}>
                <ModalHeader className="flex flex-col gap-1">
                    <span className="text-lg font-semibold text-ink-900">
                        {tString("aiOnboarding.drawerTitle")}
                    </span>
                    <span className="text-xs font-normal text-ink-600">
                        {tString("aiOnboarding.drawerSubtitle")}
                    </span>
                </ModalHeader>
                <ModalBody className="py-6">
                    <AIMenuOnboarding
                        businessId={businessId}
                        currency={currency}
                        onImportComplete={() => {
                            onImportComplete();
                            onClose();
                        }}
                        initialTab={initialTab}
                        venueName={venueName}
                        currentCategories={currentCategories}
                        onBlockingOverlayChange={(blocking) =>
                            setAllowDismiss(!blocking)
                        }
                        onUnsavedWorkChange={setHasUnsavedWork}
                    />
                </ModalBody>
            </ModalContent>
        </Modal>
        <Modal
            isOpen={isOpen && hasUnsavedWork && confirmingDiscard}
            onClose={() => setConfirmingDiscard(false)}
            size="sm"
        >
            <ModalContent>
                <ModalHeader>{tString("aiOnboarding.discardTitle")}</ModalHeader>
                <ModalBody className="text-sm text-ink-600">
                    {tString("aiOnboarding.discardBody")}
                </ModalBody>
                <ModalFooter>
                    <Button
                        variant="flat"
                        onPress={() => setConfirmingDiscard(false)}
                    >
                        {tString("aiOnboarding.discardKeep")}
                    </Button>
                    <Button
                        color="danger"
                        onPress={() => {
                            setConfirmingDiscard(false);
                            onClose();
                        }}
                    >
                        {tString("aiOnboarding.discardConfirm")}
                    </Button>
                </ModalFooter>
            </ModalContent>
        </Modal>
        </>
    );
}
