import { z } from "zod";

export const connectNodeSchema = z.object({
  nodeId: z.string().min(1, "Node ID is required"),
});

export type ConnectNodeSchema = z.infer<typeof connectNodeSchema>;

export const capacityUnits = ["MB", "GB", "TB"] as const;

export const assignNodeSchema = z
  .object({
    nodeId: z.string().min(1, "Node ID is required"),
    zone: z.string().min(1, 'Zone is required, e.g. "dc1"'),
    capacity: z.coerce.number<number>().nullish(),
    capacityUnit: z.enum(capacityUnits),
    isGateway: z.boolean(),
    tags: z.string().min(1).array(),
  })
  .refine(
    (values) => values.isGateway || (values.capacity && values.capacity > 0),
    {
      message: "Capacity is required",
      path: ["capacity"],
    }
  );

export type AssignNodeSchema = z.infer<typeof assignNodeSchema>;

export const calculateCapacity = (
  value?: number | null,
  unit?: (typeof capacityUnits)[number]
) => {
  if (!value || !unit) return 0;
  // Garage stores a layout role's capacity as an integer number of bytes.
  return Math.round(value * 1000 ** (capacityUnits.indexOf(unit) + 2));
};

const unitSize = (index: number) => 1000 ** (index + 2);

// Shows a byte count in the largest unit where it reads at least 1 and is
// exact to three decimals (1.8 TB, 900 GB). A value that is exact in no unit
// is rounded to three decimals instead; the dialog keeps the original bytes
// for that case, so rounding here never reaches Garage unless it is edited.
export const parseCapacity = (value?: number | null) => {
  if (!value) {
    return { value: 0, unit: undefined };
  }

  const round3 = (n: number) => Math.round(n * 1000) / 1000;

  for (let i = capacityUnits.length - 1; i >= 0; i--) {
    const size = unitSize(i);
    // Integer modulo is exact; dividing first and comparing decimals is not.
    if (
      value >= size &&
      Number.isInteger(value) &&
      value % (size / 1000) === 0
    ) {
      return { value: value / size, unit: capacityUnits[i] };
    }
  }

  for (let i = capacityUnits.length - 1; i >= 0; i--) {
    if (value >= unitSize(i)) {
      return { value: round3(value / unitSize(i)), unit: capacityUnits[i] };
    }
  }

  return { value: round3(value / unitSize(0)), unit: capacityUnits[0] };
};
