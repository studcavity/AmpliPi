import React from "react";
import StreamTemplates from "./StreamTemplates.json";
import TypeSelectModal from "./TypeSelectModal/TypeSelectModal";
import StreamModal from "./StreamModal/StreamModal";
import type { StreamFields } from "./StreamModal/StreamModal";

interface CreateStreamModalProps {
    showSelect: boolean;
    onClose: () => void;
}

export default function CreateStreamModal({showSelect, onClose}: CreateStreamModalProps) {
    // A wrapper for two modals so that their workflows can easily be placed wherever needed
    const [showCreate, setShowCreate] = React.useState(false);
    const [selectedType, setSelectedType] = React.useState("");

    const initEmptyStream = (type: string) => {
        const streamTemplate = StreamTemplates.filter((t) => t.type === type)[0];
        let stream: StreamFields = { type: type, disabled: false };
        streamTemplate.fields.forEach((field) => {
            // @ts-expect-error BUG: StreamTemplates.json defines no "default" for any field, so this just assigns undefined; intended fix: add defaults to the templates or drop the loop
            stream[field.name] = field.default;
        });
        return stream;
    };

    return(
        <>
            {showSelect && (
                <TypeSelectModal
                    onClose={() => {
                        onClose();
                    }}
                    onSelect={(type: string) => {
                        setSelectedType(type);
                        onClose();
                        setShowCreate(true);
                    }}
                />
            )}
            {showCreate && (
                <StreamModal
                    stream={initEmptyStream(selectedType)}
                    onClose={() => {
                        setShowCreate(false);
                    }}
                />
            )}
        </>
    )
};
