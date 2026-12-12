import React from "react";
import "./SongInfo.scss";
import { useStatusStore } from "@/App";
import CustomMarquee from "../CustomMarquee/CustomMarquee";

interface SongInfoProps extends React.HTMLAttributes<HTMLDivElement> {
    sourceId: number;
}

const SongInfo = ({
    sourceId,
    ...props
}: SongInfoProps) => {
    const info = useStatusStore((state) => state.status!.sources[sourceId].info!);
    const artistRef = React.useRef<HTMLDivElement>(null);
    const albumRef = React.useRef<HTMLDivElement>(null);
    const trackRef = React.useRef<HTMLDivElement>(null);

    return (
        <div className="song-info" {...props}>
            <div ref={artistRef} className={"artist-name"}>
                <CustomMarquee containerRef={artistRef}>{info.artist}</CustomMarquee>
            </div>

            <div ref={albumRef} className={"album-name"}>
                <CustomMarquee containerRef={albumRef}>{info.album}</CustomMarquee>
            </div>

            <div ref={trackRef} className={"track-name"}>
                <CustomMarquee containerRef={trackRef}>{info.track}</CustomMarquee>
            </div>
        </div>
    );
};

export default SongInfo;
