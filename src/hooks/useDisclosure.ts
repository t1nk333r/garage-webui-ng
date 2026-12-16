import { useCallback, useEffect, useRef, useState } from "react";

export const useDisclosure = <T = unknown>() => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const [isOpen, setIsOpen] = useState(false);
  const [data, setData] = useState<T | null | undefined>(null);

  useEffect(() => {
    const dlg = dialogRef.current;
    if (!dlg || !isOpen) return;

    const onDialogClose = () => {
      setIsOpen(false);
    };

    dlg.addEventListener("close", onDialogClose);
    return () => dlg.removeEventListener("close", onDialogClose);
  }, [dialogRef, isOpen]);

  const onOpen = useCallback((data?: T | null) => {
    setIsOpen(true);
    setData(data);
  }, []);
  const onClose = useCallback(() => setIsOpen(false), []);

  return { dialogRef, isOpen, data, onOpen, onClose };
};
