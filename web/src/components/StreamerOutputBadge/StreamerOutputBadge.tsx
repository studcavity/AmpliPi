import React from "react";
import "./StreamerOutputBadge.scss";
import { getSourceZones } from "@/pages/Home/Home";
import { useStatusStore } from "@/App";
import Chip from "../Chip/Chip";
import { getFittestRep } from "@/utils/GroupZoneFiltering";
import type { Source } from "@/types";

interface StreamerOutputChipProps {
    streamerOutput: Source;
    onClick?: () => void;
}

const StreamerOutputChip = ({ streamerOutput, onClick }: StreamerOutputChipProps) => {
    return (
        <Chip onClick={onClick}>
            <div className="streamer-output-text">{streamerOutput.name}</div>
        </Chip>
    );
};
interface StreamerOutputBadgeProps {
    sourceId: number;
    onClick?: () => void;
}

const StreamerOutputBadge = ({ sourceId, onClick }: StreamerOutputBadgeProps) => {
    const output = useStatusStore((s) =>
        s.status!.sources.find((i) => i.id == sourceId)!
    );

    const chip = <StreamerOutputChip key={sourceId} onClick={onClick} streamerOutput={output} />;
    return <div className="streamer-output-container">{chip}</div>;
};

export default StreamerOutputBadge;
