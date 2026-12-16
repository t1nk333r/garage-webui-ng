import { createDisclosure } from "@/lib/disclosure";

/** The key details dialog; `id` is the access key ID. */
export const keyDialog = createDisclosure<{ id: string }>();
