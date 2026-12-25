"use client";

import React, { useId, useRef, useState } from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Input,
  SelectItem,
} from "@nextui-org/react";
import { btnPrimaryNextUI } from "@/components/ui/buttonStyles";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { UserPlus } from "lucide-react";
import * as StaffAPI from "../../api/staff";
import { isValidEmail } from "@/lib/fieldValidation";
import { useDiscardGuard } from "@/components/business/modals/useDiscardGuard";
import { useInstance } from "@/hooks/useInstance";

type Staff = StaffAPI.StaffMember;

interface StaffInviteModalProps {
  isOpen: boolean;
  onClose: () => void;
  inviteForm: {
    email: string;
    name: string;
    role: Staff["role"];
  };
  setInviteForm: React.Dispatch<
    React.SetStateAction<{
      email: string;
      name: string;
      role: Staff["role"];
    }>
  >;
  inviteLoading: boolean;
  getRoleLabel: (role: Staff["role"]) => string;
  getRoleDescription: (role: Staff["role"]) => string;
  tString: (key: string) => string;
  handleInviteStaff: () => void;
}

export default function StaffInviteModal({
  isOpen,
  onClose,
  inviteForm,
  setInviteForm,
  inviteLoading,
  getRoleLabel,
  getRoleDescription,
  tString,
  handleInviteStaff,
}: StaffInviteModalProps) {
  // With email off the invite is not mailed: the operator shares the link.
  const emailOff = useInstance().isOff("email");
  const formId = useId();
  const nameRef = useRef<HTMLInputElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  // Single localized validation system (L5-16) — no native type=email bubbles
  // and no weak includes("@") check.
  const [errors, setErrors] = useState<{
    name?: string;
    email?: string;
    role?: string;
  }>({});

  const { requestClose, prompt } = useDiscardGuard({
    isOpen,
    isDirty: Boolean(inviteForm.name.trim() || inviteForm.email.trim()),
    isSaving: inviteLoading,
    onClose: () => {
      setErrors({});
      onClose();
    },
  });

  const validateForm = () => {
    const next: typeof errors = {};
    if (!inviteForm.name.trim()) {
      next.name = tString("error.nameRequired");
    }
    if (!inviteForm.email.trim()) {
      next.email = tString("error.emailRequired");
    } else if (!isValidEmail(inviteForm.email)) {
      next.email = tString("error.emailInvalid");
    }
    if (!inviteForm.role) {
      next.role = tString("error.roleRequired");
    }
    setErrors(next);
    if (next.name) nameRef.current?.focus();
    else if (next.email) emailRef.current?.focus();
    return Object.keys(next).length === 0;
  };

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault();
    if (!inviteLoading && validateForm()) {
      handleInviteStaff();
    }
  };
  return (
    <>
    <Modal
      scrollBehavior="inside"
      isOpen={isOpen}
      onClose={requestClose}
      size="2xl"
    >
      <ModalContent>
        <ModalHeader className="flex flex-col gap-1">
          <div className="flex items-center gap-3">
            <div className="p-2 rounded-lg bg-brand/10">
              <UserPlus className="w-5 h-5 text-brand" />
            </div>
            <div>
              <h3 className="text-xl font-semibold">
                {tString("modals.invite.title")}
              </h3>
              <p className="text-sm font-normal text-ink-600">
                {tString(
                  emailOff
                    ? "modals.invite.noteDescriptionNoEmail"
                    : "modals.invite.noteDescription",
                )}
              </p>
            </div>
          </div>
        </ModalHeader>
        <ModalBody>
          <form
            id={formId}
            noValidate
            onSubmit={handleSubmit}
            className="space-y-4"
          >
            <Input
              ref={nameRef}
              autoFocus
              label={tString("modals.invite.fullName")}
              placeholder={tString("modals.invite.fullNamePlaceholder")}
              value={inviteForm.name}
              onValueChange={(value) => {
                setInviteForm((prev) => ({ ...prev, name: value }));
                setErrors((prev) => ({ ...prev, name: undefined }));
              }}
              variant="bordered"
              size="lg"
              isRequired
              isInvalid={!!errors.name}
              errorMessage={errors.name}
              data-testid="staff-invite-name"
            />

            <Input
              ref={emailRef}
              label={tString("modals.invite.email")}
              placeholder={tString("modals.invite.emailPlaceholder")}
              type="text"
              inputMode="email"
              value={inviteForm.email}
              onValueChange={(value) => {
                setInviteForm((prev) => ({ ...prev, email: value }));
                setErrors((prev) => ({ ...prev, email: undefined }));
              }}
              variant="bordered"
              size="lg"
              isRequired
              isInvalid={!!errors.email}
              errorMessage={errors.email}
              data-testid="staff-invite-email"
            />

            <LabelledSelect
              label={tString("modals.invite.role")}
              placeholder={tString("modals.invite.rolePlaceholder")}
              selectedKeys={[inviteForm.role]}
              // Picking the chosen role again would clear it.
              disallowEmptySelection
              onSelectionChange={(keys) => {
                const role = Array.from(keys)[0] as Staff["role"] | undefined;
                if (!role) return;
                setInviteForm((prev) => ({ ...prev, role }));
              }}
              variant="bordered"
              size="lg"
              isRequired
              isInvalid={!!errors.role}
              errorMessage={errors.role}
            >
              {(
                ["manager", "server", "host", "kitchen"] as Staff["role"][]
              ).map((role) => (
                <SelectItem
                  key={role}
                  value={role}
                  textValue={getRoleLabel(role)}
                >
                  <div className="flex flex-col">
                    <span className="font-medium">{getRoleLabel(role)}</span>
                    <span className="text-xs text-default-500">
                      {getRoleDescription(role)}
                    </span>
                  </div>
                </SelectItem>
              ))}
            </LabelledSelect>
          </form>
        </ModalBody>
        <ModalFooter>
          <Button variant="light" radius="full" className="min-h-11" onPress={requestClose}>
            {tString("modals.invite.cancel")}
          </Button>
          <Button
            type="submit"
            form={formId}
            radius="full"
            isLoading={inviteLoading}
            className={`min-h-11 ${btnPrimaryNextUI}`}
          >
            {tString(
              emailOff
                ? "modals.invite.createLink"
                : "modals.invite.sendInvitation",
            )}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
    {prompt}
    </>
  );
}
