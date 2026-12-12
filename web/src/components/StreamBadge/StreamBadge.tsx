import React from "react";
import "./StreamBadge.scss";
import { useStatusStore } from "@/App";
import Chip from "@/components/Chip/Chip";
import { getIcon } from "@/utils/getIcon";

interface StreamBadgeProps {
    sourceId: number;
    onClick: () => void;
}

const StreamBadge = ({ sourceId, onClick }: StreamBadgeProps) => {
    const info = useStatusStore((s) => s.status!.sources[sourceId].info)!;
    const name = info.name.split(" - ")[0];

    const icon = getIcon(info.type);

    return (
        <Chip onClick={onClick} style={{ maxWidth: "60vw" }}>
            <img src={icon} className="stream-badge-icon" alt="stream icon" />
            <div className="stream-badge-name">{name}</div>
        </Chip>
    );
};

export default StreamBadge;
