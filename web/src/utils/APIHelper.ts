import type { Status, Zone } from "@/types";
import { getSourceInputType } from "./getSourceInputType";

export const zoneIdToZone = (id: number, zones: Zone[]) => zones.filter((it) => it.id === id)[0];

// returns promise so that you can chain together more fetches
// TODO: this should be a new endpoint. could benefit from combining the stream/zone transfer into one operation.
export const moveSourceContents = (status: Status, fromId: number, toId: number) => {
    const zones = status.zones;
    const sources = status.sources;

    const zoneIds = zones.filter((z) => z.source_id === fromId).map((z) => z.id);
    const fromSource = sources[fromId];
    const fromStreamInput = fromSource.input;
    const streamType = getSourceInputType(fromSource);

    if (streamType === "digital") {
        return fetch(`/api/sources/${toId}`, {
            method: "PATCH",
            headers: { "Content-type": "application/json" },
            body: JSON.stringify({
                input: fromStreamInput,
            }),
        }).then(
            // @ts-expect-error BUG: .then() is given a Promise, so the zone PATCH fires immediately instead of after the source PATCH
            fetch("/api/zones", {
                method: "PATCH",
                headers: { "Content-type": "application/json" },
                body: JSON.stringify({
                    zones: zoneIds,
                    update: {
                        source_id: toId,
                    },
                }),
            })
        );
    } else {
        return fetch("/api/zones", {
            method: "PATCH",
            headers: { "Content-type": "application/json" },
            body: JSON.stringify({
                zones: zoneIds,
                update: {
                    source_id: toId,
                },
            }),
        });
    }
};

export const setSourceStream = (sourceId: number, streamId: number) => {
    return fetch(`/api/sources/${sourceId}`, {
        method: "PATCH",
        headers: { "Content-type": "application/json" },
        body: JSON.stringify({ input: `stream=${streamId}` }),
    });
};
