import { Modal } from "react-daisyui";
import Button from "@/components/ui/button";
import { LifecycleRule } from "../../types";
import { describeExpiration, describeScope } from "./lifecycle";

type Props = {
  /** The rules in the set being saved that delete objects. */
  rules: LifecycleRule[];
  isOpen: boolean;
  onCancel: () => void;
  onConfirm: () => void;
};

/**
 * Asked before any rule set with an enabled expiration is saved: Garage keeps
 * no versions, so what a rule deletes cannot be brought back.
 */
const LifecycleConfirm = ({ rules, isOpen, onCancel, onConfirm }: Props) => {
  return (
    <Modal open={isOpen}>
      <Modal.Header>Delete objects automatically?</Modal.Header>
      <Modal.Body>
        <p>
          Garage will delete the objects these rules match at its next daily
          run. Deleted objects cannot be recovered.
        </p>
        <ul className="mt-2 list-disc pl-5 text-sm">
          {rules.map((rule, i) => (
            <li key={`${rule.id}-${i}`}>
              <span className="font-medium">{describeScope(rule)}</span>:{" "}
              {describeExpiration(rule)}
            </li>
          ))}
        </ul>
      </Modal.Body>
      <Modal.Actions>
        <Button color="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button color="warning" onClick={onConfirm}>
          Save rules
        </Button>
      </Modal.Actions>
    </Modal>
  );
};

export default LifecycleConfirm;
