"use client";

import React, { useState } from "react";
import { Power, Globe } from "lucide-react";
import {
    Modal,
    ModalContent,
    ModalHeader,
    ModalBody,
    ModalFooter,
    Button,
} from "@nextui-org/react";
import {
    useSimpleLocale,
    getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import ActivationPanel from "./shared/ActivationPanel";
import ConfirmationModal from "./modals/ConfirmationModal";
import { btnPrimaryNextUI, btnSecondaryNextUI } from "@/components/ui/buttonStyles";

interface BusinessPageToggleProps {
    enabled: boolean;
    onToggle: (enabled: boolean) => Promise<void>;
    loading?: boolean;
    variant?: "card" | "button";
}

export const BusinessPageToggle: React.FC<BusinessPageToggleProps> = ({
    enabled,
    onToggle,
    loading = false,
    variant = "card",
}) => {
    const { locale } = useSimpleLocale();
    const [showConfirmModal, setShowConfirmModal] = useState(false);
    const [showEnableModal, setShowEnableModal] = useState(false);
    const [actionLoading, setActionLoading] = useState(false);

    const tString = (key: string): string => {
        const fullKey = `businessSettings.businessPage.${key}`;
        const result = getTranslation(fullKey, locale);
        return Array.isArray(result) ? result[0] || key : (result as string);
    };

    const handleToggle = async (newEnabled: boolean) => {
        setActionLoading(true);
        try {
            await onToggle(newEnabled);
            setShowConfirmModal(false);
            setShowEnableModal(false);
        } catch (error) {
            console.error("Failed to toggle:", error);
        } finally {
            setActionLoading(false);
        }
    };

    if (loading) return null;

    // Button Variant (To Disable)
    if (variant === "button") {
        if (!enabled) return null;

        return (
            <>
                <Button
                    onPress={() => setShowConfirmModal(true)}
                    isDisabled={loading || actionLoading}
                    variant="bordered"
                    radius="full"
                    className={`min-h-11 ${btnSecondaryNextUI}`}
                    startContent={<Power className="w-4 h-4" />}
                >
                    {tString("button.disable")}
                </Button>

                <ConfirmationModal
                    isOpen={showConfirmModal}
                    onOpenChange={() => setShowConfirmModal(false)}
                    title={tString("disableModal.title")}
                    description={tString("disableModal.description")}
                    confirmLabel={tString("disableModal.buttons.confirm")}
                    cancelLabel={tString("disableModal.buttons.cancel")}
                    onConfirm={() => handleToggle(false)}
                />
            </>
        );
    }

    // Card Variant (To Enable)
    if (variant === "card" && enabled) return null;

    return (
        <>
            <ActivationPanel
                icon={Globe}
                title={tString("activationCard.title")}
                description={tString("activationCard.description")}
                features={[
                    {
                        title: tString("activationCard.features.showcase.title"),
                        description: tString("activationCard.features.showcase.description"),
                    },
                    {
                        title: tString("activationCard.features.seo.title"),
                        description: tString("activationCard.features.seo.description"),
                    },
                ]}
                action={
                    <Button
                        radius="full"
                        className={`min-h-11 ${btnPrimaryNextUI}`}
                        onPress={() => setShowEnableModal(true)}
                        isLoading={actionLoading}
                    >
                        {tString("activationCard.buttons.activate")}
                    </Button>
                }
                footnote={tString("activationCard.footnote")}
            />

            <Modal isOpen={showEnableModal} onClose={() => setShowEnableModal(false)}>
                <ModalContent>
                    <ModalHeader className="flex flex-col gap-1">
                        {tString("enableModal.title")}
                    </ModalHeader>
                    <ModalBody>
                        <p className="text-ink-600">
                            {tString("enableModal.description")}
                        </p>
                    </ModalBody>
                    <ModalFooter>
                        <Button
                            variant="light"
                            onPress={() => setShowEnableModal(false)}
                            isDisabled={actionLoading}
                            radius="full"
                            className="min-h-11 font-medium text-ink-700 hover:bg-warm-100"
                        >
                            {tString("enableModal.buttons.cancel")}
                        </Button>
                        <Button
                            radius="full"
                            className={`min-h-11 ${btnPrimaryNextUI}`}
                            onPress={() => handleToggle(true)}
                            isLoading={actionLoading}
                        >
                            {tString("enableModal.buttons.confirm")}
                        </Button>
                    </ModalFooter>
                </ModalContent>
            </Modal>
        </>
    );
};
