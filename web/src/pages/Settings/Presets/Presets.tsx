import React from "react";
import PageHeader from "@/components/PageHeader/PageHeader";
import "../PageBody.scss";
import "./Presets.scss";
import { useStatusStore } from "@/App";
import { Fab } from "@mui/material";
import AddIcon from "@mui/icons-material/Add";
import CreatePresetModal from "@/components/CreatePresetModal/CreatePresetModal";
import EditPresetModal from "./EditPresetModal/EditPresetModal";
import { PlaylistAdd } from "@mui/icons-material";
import List from "@mui/material/List/List";
import ListItemButton from "@mui/material/ListItemButton";
import Divider from "@mui/material/Divider";
import type { Preset } from "@/types";

const PresetListItem = ({ preset }: { preset: Preset }) => {
    const [presetOpen, setPresetOpen] = React.useState(false);

    return (
        <>
            <ListItemButton onClick={() => setPresetOpen(true)} className="presets-list-item-button">
                <div className="presets-item-icon">
                    <PlaylistAdd fontSize="inherit" />
                </div>
                {preset.name}
                {presetOpen && (
                    <EditPresetModal onClose={() => setPresetOpen(false)} preset={preset} />
                )}
            </ListItemButton>
            <Divider component="li" />
        </>
    );
};

interface PresetsProps {
    onClose: () => void;
}

const Presets = ({ onClose }: PresetsProps) => {
    const [createModalOpen, setCreateModalOpen] = React.useState(false);
    const presets = useStatusStore((s) => s.status!.presets);

    const presetListItems = presets.map((preset) => (
        <PresetListItem preset={preset} key={preset.id} />
    ));

    return (
        <div className="page-container">
            <PageHeader title="Presets" onClose={onClose} />
            <div className="page-body">
                <List>{presetListItems}</List>
            </div>
            <div className="add-button">
                <Fab
                    onClick={() => {
                        setCreateModalOpen(true);
                    }}
                >
                    <AddIcon />
                </Fab>
            </div>
            {createModalOpen && (
                <CreatePresetModal onClose={() => setCreateModalOpen(false)} />
            )}
        </div>
    );
};

export default Presets;
