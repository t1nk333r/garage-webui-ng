import { FolderPlus, FolderUp, UploadIcon } from "lucide-react";
import Button from "@/components/ui/button";
import { usePutObject } from "./hooks";
import { toast } from "sonner";
import { handleError } from "@/lib/utils";
import { useQueryClient } from "@tanstack/react-query";
import { useBucketContext } from "../context";
import { useDisclosure } from "@/hooks/useDisclosure";
import { Modal } from "react-daisyui";
import { createFolderSchema, CreateFolderSchema } from "./schema";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { InputField } from "@/components/ui/input";
import { useEffect } from "react";
import { useAuth } from "@/hooks/useAuth";
import { queuePreparedUploads } from "./queue-uploads";
import { entriesFromFileList } from "./upload-paths";

type Props = {
  prefix: string;
};

const Actions = ({ prefix }: Props) => {
  const { canWrite } = useAuth();
  const { browseName } = useBucketContext();

  // One picker for both buttons: `directory` makes the dialog choose a
  // folder, and every file then carries its path inside it.
  const pick = (directory: boolean) => {
    const input = document.createElement("input");
    input.type = "file";
    if (directory) {
      input.webkitdirectory = true;
    } else {
      input.multiple = true;
    }

    input.onchange = (e) => {
      const files = (e.target as HTMLInputElement).files;
      if (!files?.length) {
        return;
      }

      queuePreparedUploads(
        browseName,
        prefix,
        entriesFromFileList(files),
        files.length
      );
    };

    input.click();
    input.remove();
  };

  if (!canWrite) {
    // Upload + Create Folder are the only actions here; nothing read-only
    // to keep for a viewer.
    return null;
  }

  return (
    <>
      <CreateFolderAction prefix={prefix} />
      {/* <Button icon={FilePlus} color="ghost" /> */}
      <Button
        icon={UploadIcon}
        color="ghost"
        title="Upload files"
        onClick={() => pick(false)}
      />
      <Button
        icon={FolderUp}
        color="ghost"
        title="Upload folder"
        onClick={() => pick(true)}
      />
      {/* <Button icon={EllipsisVertical} color="ghost" /> */}
    </>
  );
};

type CreateFolderActionProps = {
  prefix: string;
};

const CreateFolderAction = ({ prefix }: CreateFolderActionProps) => {
  const { isOpen, onOpen, onClose } = useDisclosure();
  const { browseName } = useBucketContext();
  const queryClient = useQueryClient();

  const form = useForm<CreateFolderSchema>({
    resolver: zodResolver(createFolderSchema),
    defaultValues: { name: "" },
  });

  useEffect(() => {
    if (isOpen) form.setFocus("name");
  }, [isOpen, form]);

  const createFolder = usePutObject(browseName, {
    onSuccess: () => {
      toast.success("Folder created");
      queryClient.invalidateQueries({ queryKey: ["browse", browseName] });
      onClose();
      form.reset();
    },
    onError: handleError,
  });

  const onSubmit = form.handleSubmit((values) => {
    createFolder.mutate({ key: `${prefix}${values.name}/`, file: null });
  });

  return (
    <>
      <Button
        icon={FolderPlus}
        color="ghost"
        onClick={onOpen}
        title="Create folder"
      />

      <Modal open={isOpen}>
        <Modal.Header>Create folder</Modal.Header>

        <Modal.Body>
          <form onSubmit={onSubmit}>
            <InputField form={form} name="name" title="Name" />
          </form>
        </Modal.Body>

        <Modal.Actions>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            color="primary"
            onClick={onSubmit}
            disabled={createFolder.isPending}
          >
            Submit
          </Button>
        </Modal.Actions>
      </Modal>
    </>
  );
};

export default Actions;
