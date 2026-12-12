import React from "react";
import "./EditPresetModal.scss";
import ModalCard from "@/components/ModalCard/ModalCard";
import TextField from "@mui/material/TextField";
import type { Preset } from "@/types";

interface EditPresetModalProps {
    onClose: () => void;
    preset: Preset;
}

const EditPresetModal = ({ onClose, preset }: EditPresetModalProps) => {
    const [name, setName] = React.useState(preset.name);

    const editPreset = () => {
        const preset_copy = JSON.parse(JSON.stringify(preset));
        preset_copy.name = name;
        fetch(`/api/presets/${preset.id}`, {
            method: "PATCH",
            headers: { "Content-type": "application/json" },
            body: JSON.stringify(preset_copy),
        });
    };

    const deletePreset = () => {
        fetch(`/api/presets/${preset.id}`, { method: "DELETE" });
    };

    return (
        <ModalCard
            onClose={onClose}
            buttons={[
                [ "Confirm", () => { editPreset(); onClose(); } ],
                [ "Delete", () => { deletePreset(); onClose(); } ]
            ]}
        >
            <div className="preset-name">Edit Preset</div>
            <div className="preset-name-input-container">
                <div>Name</div>
                <TextField
                    className="preset-name-input"
                    fullWidth
                    type="text"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                />
            </div>
        </ModalCard>
    );
};

export default EditPresetModal;
