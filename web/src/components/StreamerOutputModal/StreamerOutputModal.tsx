import React from "react";
import "./StreamerOutputModal.scss";
import ModalCard from "@/components/ModalCard/ModalCard";
import Checkbox from "@mui/material/Checkbox";
import { useState } from "react";
import { useStatusStore } from "@/App";
import SpeakerIcon from "@mui/icons-material/Speaker";
import SpeakerGroupIcon from "@mui/icons-material/SpeakerGroup";
import ListItem from "@/components/List/ListItem/ListItem";
import List from "@/components/List/List";
import type { Source } from "@/types";

const LIST_ITEM_FONT_SIZE = "1.5rem";

interface StreamerOutputModalProps {
    onApply: (id: number) => void;
    onClose: () => void;
}

const StreamerOutputModal = ({
    onApply,
    onClose,
}: StreamerOutputModalProps) => {
    const outputs = useStatusStore((s) => s.status!.sources);

    const StreamerOutputModalOutputItem = (props: { output: Source }) => {
        const {
            output,
            // defaultSelected, commented out due to non-use
        } = props;
        return (
            <ListItem
                name={output.name}
                nameFontSize={LIST_ITEM_FONT_SIZE}
                onClick={() => {
                    onApply(output.id);
                    onClose();
                }}
                key={output.id}
            >
                <div className="streamer-output-icon">
                    <SpeakerIcon />
                </div>
            </ListItem>
        );
    };
    // StreamerOutputModalZoneItem.defaultProps = {
    //     defaultSelected: false,
    // };

    const setOutput = (output: Source) => {
        fetch(`/api/sources/${output.id}`, {
            method: "PATCH",
            headers: {
                "Content-type": "application/json",
            },
            body: JSON.stringify({
                // @ts-expect-error BUG: streamId is undefined (ReferenceError if called; setOutput is unused); intended fix: take streamId as a parameter or remove the dead function
                input: `stream=${streamId}`,
            }),
        });
    };

    const outputItems = outputs.map((output) => {
        return StreamerOutputModalOutputItem({
            output: output,
        });
    });

    return (
        <ModalCard
            buttons={[
                [ "Cancel", onClose ]
            ]}
            onClose={onClose}
            header="Select Output"
        >
            <List>
                {outputItems}
            </List>
        </ModalCard>
    );
};

export default StreamerOutputModal;
