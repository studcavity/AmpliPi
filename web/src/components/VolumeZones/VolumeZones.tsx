import React from "react";
import "./VolumesZones.scss";
import ZoneVolumeSlider from "../ZoneVolumeSlider/ZoneVolumeSlider";
import GroupVolumeSlider from "../GroupVolumeSlider/GroupVolumeSlider";
import Card from "../Card/Card";

import type { Group, Zone } from "@/types";

interface VolumeZonesProps {
    sourceId: number;
    open: boolean;
    zones: Zone[];
    groups: Group[];
    groupsLeft: Group[];
    alone?: boolean;
}

const VolumeZones = ({ sourceId, open, zones, groups, groupsLeft, alone = false }: VolumeZonesProps) => {
    const groupVolumeSliders: React.ReactNode[] = [];
    for (const group of groups) {
        groupVolumeSliders.push(
            <Card secondary={!alone} className={`group-vol-card ${!alone ? "vol-margin" : ""}`} key={group.id}>
                <GroupVolumeSlider
                    alone={alone}
                    groupId={group.id}
                    sourceId={sourceId}
                    groupsLeft={groupsLeft}
                />
            </Card>
        );
    }

    const zoneVolumeSliders: React.ReactNode[] = [];
    zones.forEach((zone) => {
        zoneVolumeSliders.push(
            <Card secondary={!alone} className={`zone-vol-card ${!alone ? "vol-margin" : ""}`} key={zone.id}>
                <ZoneVolumeSlider alone={alone} zoneId={zone.id} />
            </Card>
        );
    });

    if(open){
        return (
            <div className="volume-sliders-container">
                {groupVolumeSliders}
                {zoneVolumeSliders}
            </div>
        );
    }
};

export default VolumeZones;
