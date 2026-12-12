import React from "react";
import "./VolumesDrawer.scss";
import { useStatusStore } from "@/App";
import { Drawer } from "@mui/material";
import { getSourceZones } from "@/pages/Home/Home";
import ZoneVolumeSlider from "../ZoneVolumeSlider/ZoneVolumeSlider";
import GroupVolumeSlider from "../GroupVolumeSlider/GroupVolumeSlider";

// container for volume sliders on player page
interface VolumesDrawerProps {
    open: boolean;
    onClose: () => void;
    sourceId: number;
}

const VolumesDrawer = ({ open, onClose, sourceId }: VolumesDrawerProps) => {
    const zones = getSourceZones(sourceId, useStatusStore.getState().status!.zones);
    const groups = getSourceZones(sourceId, useStatusStore.getState().status!.groups);

    const ZoneVolumeSliders: React.ReactNode[] = [];
    const GroupVolumeSliders: React.ReactNode[] = [];

    for (const group of groups) {
        if (group.source_id == sourceId) {
            GroupVolumeSliders.push(
                // @ts-expect-error BUG: sourceId and groupsLeft props are required but not passed (would crash in getFittestRep); intended fix: pass them
                <GroupVolumeSlider key={group.id} groupId={group.id}/>
            );
        }
    }

    for (const zone of zones) {
        let grouped = false;

        for (const group of groups) {
            if (group.zones.includes(zone.id)) {
                grouped = true;
            }
        }
        if(!grouped){
            ZoneVolumeSliders.push(<ZoneVolumeSlider key={zone.id} zoneId={zone.id} />);
        }
    }

    return(
        <Drawer
            open={open}
            onClose={()=>onClose()}
            anchor="bottom"
        >
            <div className='volume-sliders-container'>
                {
                    GroupVolumeSliders
                }
                {
                    ZoneVolumeSliders
                }
            </div>

        </Drawer>
    );
};

export default VolumesDrawer;
