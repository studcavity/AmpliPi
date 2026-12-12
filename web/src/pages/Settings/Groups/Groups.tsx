import React from "react";
import PageHeader from "@/components/PageHeader/PageHeader";
import "../PageBody.scss";
import "./Groups.scss";
import { useStatusStore } from "@/App";
import { Fab } from "@mui/material";
import AddIcon from "@mui/icons-material/Add";
import GroupModal from "./GroupModal/GroupModal";
import { SpeakerGroup } from "@mui/icons-material";
import List from "@mui/material/List/List";
import ListItemButton from "@mui/material/ListItemButton";
import Divider from "@mui/material/Divider";
import type { Group, Zone } from "@/types";

interface GroupListItemProps {
    group: Group;
    zones: Zone[];
}

const GroupListItem = ({ group, zones }: GroupListItemProps) => {
    const [modalOpen, setModalOpen] = React.useState(false);

    const editGroup = (name: string, zones: number[]) => {
        fetch("/api/groups/" + group.id, {
            method: "PATCH",
            headers: { "Content-type": "application/json" },
            body: JSON.stringify({ name: name, zones: zones }),
        });
    };

    const deleteGroup = () => {
        fetch("/api/groups/" + group.id, { method: "DELETE" });
    };

    return (
        <>
            <ListItemButton
                style={{fontSize: "2rem"}}
                onClick={() => {
                    setModalOpen(true);
                }}
            >
                <div className="groups-group-icon">
                    <SpeakerGroup fontSize="inherit" />
                </div>
                {group.name}
                {modalOpen && (
                    <GroupModal
                        group={group}
                        zones={zones}
                        onClose={() => {
                            setModalOpen(false);
                        }}
                        del={deleteGroup}
                        apply={editGroup}
                    />
                )}
            </ListItemButton>
            <Divider component="li" />
        </>
    );
};

const addGroup = (name: string, zones: number[]) => {
    fetch("/api/group", {
        method: "POST",
        headers: { "Content-type": "application/json" },
        body: JSON.stringify({ name: name, zones: zones }),
    });
};

interface GroupsProps {
    onClose: () => void;
}

const Groups = ({ onClose }: GroupsProps) => {
    const groups = useStatusStore((s) => s.status!.groups);
    const zones = useStatusStore((s) => s.status!.zones);
    const [modalOpen, setModalOpen] = React.useState(false);

    const groupsListItems = groups.map((group) => {
        return <GroupListItem key={group.id} group={group} zones={zones} />;
    });

    return (
        <div className="page-container">
            <PageHeader title="Groups" onClose={onClose} />
            <div className="page-body">
                <List>{groupsListItems}</List>
            </div>
            <div className="add-button">
                <Fab
                    onClick={() => {
                        setModalOpen(true);
                    }}
                >
                    <AddIcon />
                </Fab>
            </div>
            {modalOpen && (
                <GroupModal
                    group={{ name: "New Group", zones: [] }}
                    zones={zones}
                    onClose={() => setModalOpen(false)}
                    apply={addGroup}
                />
            )}
        </div>
    );
};

export default Groups;
