import Button from "@/components/ui/button";
import Input from "@/components/ui/input";
import { ReactNode, useEffect, useState } from "react";
import { Modal } from "react-daisyui";

type Props = {
  isOpen: boolean;
  title: string;
  children: ReactNode;
  confirmLabel: string;
  /** "error" for something that cannot be undone. */
  color?: "primary" | "warning" | "error";
  /** When set, the button stays disabled until this exact text is typed. */
  phrase?: string;
  busy?: boolean;
  onCancel: () => void;
  onConfirm: () => void;
};

/** A confirmation step for an operation, optionally gated on a typed phrase. */
const ConfirmDialog = ({
  isOpen,
  title,
  children,
  confirmLabel,
  color = "primary",
  phrase,
  busy,
  onCancel,
  onConfirm,
}: Props) => {
  const [typed, setTyped] = useState("");

  useEffect(() => {
    if (!isOpen) setTyped("");
  }, [isOpen]);

  const ready = !phrase || typed.trim() === phrase;

  return (
    <Modal open={isOpen} backdrop>
      <Modal.Header className="mb-1">{title}</Modal.Header>
      <Modal.Body className="text-sm space-y-2">
        {children}
        {phrase ? (
          <label className="block pt-2">
            <span className="block mb-1">
              Type <span className="font-mono font-semibold">{phrase}</span> to
              confirm.
            </span>
            <Input
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              autoComplete="off"
              aria-label={`Type ${phrase} to confirm`}
            />
          </label>
        ) : null}
      </Modal.Body>
      <Modal.Actions>
        <Button color="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button color={color} disabled={!ready || busy} onClick={onConfirm}>
          {confirmLabel}
        </Button>
      </Modal.Actions>
    </Modal>
  );
};

export default ConfirmDialog;
