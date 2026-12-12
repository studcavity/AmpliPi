import React from "react";
import "./StreamBar.scss";

import { useStatusStore } from "@/App";
import { getIcon } from "@/utils/getIcon";
import CustomMarquee from "../CustomMarquee/CustomMarquee";

interface StreamBarProps {
    sourceId: number;
    onClick?: () => void;
}

const StreamBar = ({ sourceId, onClick }: StreamBarProps) => {
    const nameRef = React.useRef<HTMLDivElement>(null);
    const nametype = useStatusStore(
        (state) => state.status!.sources[sourceId].info!.name
    ).split(" - ");
    const type = nametype[1];
    const name = nametype[0];

    const icon = getIcon(type);
    //TODO: populate this with icons or add endpoint to get icons
    // code will be shared with StreamBadge, should be put somewhere else and imported
    return (
        <div onClick={onClick} className="stream-bar">
            <div className="stream-bar-name" ref={nameRef}><CustomMarquee containerRef={nameRef}>{name}</CustomMarquee></div>
            <img src={icon} className="stream-bar-icon" alt="stream icon" />
        </div>
    );
};

export default StreamBar;
