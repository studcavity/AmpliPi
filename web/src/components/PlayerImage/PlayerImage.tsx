import React from "react";
import "./PlayerImage.scss";
import { useStatusStore } from "@/App";

const PlayerImage = ({ sourceId }: { sourceId: number }) => {
    const img_url = useStatusStore((s) => s.status!.sources[sourceId].info!.img_url);
    return <img src={img_url ?? undefined} className="image" />;
};

export default PlayerImage;
