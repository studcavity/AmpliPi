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
                <CustomMarquee children={info.artist} containerRef={artistRef} />
            </div>

            <div ref={albumRef} className={"album-name"}>
                <CustomMarquee children={info.album} containerRef={albumRef} />
            </div>

            <div ref={trackRef} className={"track-name"}>
                <CustomMarquee children={info.track} containerRef={trackRef} />
            </div>
        </div>
    );
};

export default SongInfo;
