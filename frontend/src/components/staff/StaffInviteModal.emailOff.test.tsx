/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import StaffInviteModal from "./StaffInviteModal";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

function renderModal() {
  return render(
    <StaffInviteModal
      isOpen
      onClose={jest.fn()}
      inviteForm={{ email: "", name: "", role: "server" }}
      setInviteForm={jest.fn()}
      inviteLoading={false}
      getRoleLabel={(r) => r}
      getRoleDescription={(r) => `${r}-desc`}
      tString={(k) => k}
      handleInviteStaff={jest.fn()}
    />,
  );
}

describe("StaffInviteModal note vs features.email", () => {
  afterEach(() => resetInstanceCacheForTests());

  it("promises an email invitation when email is on", () => {
    setInstanceForTests(
      parseInstanceInfo({
        registration_mode: "invite",
        features: { email: true },
      }),
    );
    renderModal();
    expect(
      screen.getAllByText(/modals\.invite\.noteDescription$/).length,
    ).toBeGreaterThan(0);
    expect(
      screen.queryByText(/modals\.invite\.noteDescriptionNoEmail/),
    ).toBeNull();
  });

  it("points at the copyable invite link when email is off", () => {
    setInstanceForTests(
      parseInstanceInfo({
        registration_mode: "invite",
        features: { email: false },
      }),
    );
    renderModal();
    expect(
      screen.getAllByText(/modals\.invite\.noteDescriptionNoEmail/).length,
    ).toBeGreaterThan(0);
    expect(screen.queryByText(/modals\.invite\.noteDescription$/)).toBeNull();
    expect(
      screen.getByRole("button", { name: "modals.invite.createLink" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("modals.invite.sendInvitation")).toBeNull();
  });
});

describe("StaffInviteModal and the Back button", () => {
  const open = (name: string) => {
    const onClose = jest.fn();
    render(
      <StaffInviteModal
        isOpen
        onClose={onClose}
        inviteForm={{ email: "", name, role: "server" }}
        setInviteForm={jest.fn()}
        inviteLoading={false}
        getRoleLabel={(r) => r}
        getRoleDescription={(r) => r}
        tString={(k) => k}
        handleInviteStaff={jest.fn()}
      />,
    );
    return onClose;
  };
  const back = () =>
    act(async () => {
      window.dispatchEvent(new PopStateEvent("popstate"));
    });

  it("closes an empty form at once", async () => {
    const onClose = open("");
    await back();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("asks before it drops what was typed", async () => {
    const onClose = open("Ana");
    await back();
    expect(onClose).not.toHaveBeenCalled();
    expect(await screen.findByText("Discard your changes?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
  });
});
