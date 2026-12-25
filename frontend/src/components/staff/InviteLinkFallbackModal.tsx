"use client";

import React from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Input,
} from "@nextui-org/react";
import { Copy, Share2 } from "lucide-react";
import { useBackToClose } from "@/components/business/modals/useBackToClose";
import { humanizeDurationMinutes } from "@/utils/humanizeDuration";
import { toast } from "react-hot-toast";
import {
  btnPrimaryNextUI,
  btnSecondaryNextUI,
} from "@/components/ui/buttonStyles";

interface InviteLinkFallbackModalProps {
  isOpen: boolean;
  /** Which message group to show: the invite link, or a member's sign-in link. */
  copyKey?: "inviteFallback" | "signInLink";
  minutes?: number;
  /** Who gets the link; falls back to the email address. */
  name?: string;
  email: string;
  /** Email is off here, so nothing failed: the link is the normal way. */
  emailOff?: boolean;
  invitationUrl: string;
  onClose: () => void;
  tString: (key: string) => string;
}

// P2-21: the inviter shares the link when the server did not email it. They
// are already authorized to mint invitations, so showing them the tokenized
// link grants no new privilege.
export default function InviteLinkFallbackModal({
  isOpen,
  copyKey = "inviteFallback",
  minutes,
  name,
  email,
  emailOff = false,
  invitationUrl,
  onClose,
  tString,
}: InviteLinkFallbackModalProps) {
  useBackToClose(isOpen, onClose);
  const canShare =
    typeof navigator !== "undefined" && typeof navigator.share === "function";
  const fill = (text: string) =>
    text
      .replaceAll("{name}", name?.trim() || email)
      .replaceAll("{email}", email)
      .replaceAll("{duration}", humanizeDurationMinutes(minutes ?? 0));

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(invitationUrl);
      toast.success(tString(`${copyKey}.copied`));
    } catch {
      toast.error(tString(`${copyKey}.copyFailed`));
    }
  };

  const handleShare = async () => {
    try {
      await navigator.share({ url: invitationUrl });
    } catch (error) {
      // Closing the share sheet is not a failure.
      if ((error as Error)?.name !== "AbortError") await handleCopy();
    }
  };

  const descriptionKey =
    copyKey === "inviteFallback" && emailOff
      ? "inviteFallback.descriptionNoEmail"
      : `${copyKey}.description`;

  return (
    <Modal isOpen={isOpen} onClose={onClose} size="lg">
      <ModalContent>
        <ModalHeader>{fill(tString(`${copyKey}.title`))}</ModalHeader>
        <ModalBody>
          <p className="text-sm text-ink-600">
            {fill(tString(descriptionKey))}
          </p>
          <Input
            isReadOnly
            value={invitationUrl}
            variant="bordered"
            size="lg"
            aria-label={tString(`${copyKey}.linkLabel`)}
            onFocus={(event) => (event.target as HTMLInputElement).select?.()}
          />
        </ModalBody>
        <ModalFooter className="flex-wrap">
          <Button
            variant="light"
            radius="full"
            className="min-h-11"
            onPress={onClose}
          >
            {tString(`${copyKey}.done`)}
          </Button>
          <Button
            variant={canShare ? "bordered" : "solid"}
            radius="full"
            className={`min-h-11 ${canShare ? btnSecondaryNextUI : btnPrimaryNextUI}`}
            startContent={<Copy className="h-4 w-4" aria-hidden="true" />}
            onPress={handleCopy}
          >
            {tString(`${copyKey}.copy`)}
          </Button>
          {canShare ? (
            <Button
              radius="full"
              className={`min-h-11 ${btnPrimaryNextUI}`}
              startContent={<Share2 className="h-4 w-4" aria-hidden="true" />}
              onPress={handleShare}
            >
              {tString(`${copyKey}.share`)}
            </Button>
          ) : null}
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
