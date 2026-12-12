import React from "react";
import { create } from "zustand";
import { useStatusStore } from "@/App";
import { getSourceInputType } from "@/utils/getSourceInputType";
import produce from "immer";
import type { Group, Source, Status, Zone } from "@/types";

import ModalCard from "@/components/ModalCard/ModalCard";
import "./CreatePresetModal.scss";

import Checkbox from "@mui/material/Checkbox";
import Switch from "@mui/material/Switch";
import FormControlLabel from "@mui/material/FormControlLabel";
import Box from "@mui/material/Box";
import TextField from "@mui/material/TextField";

let is_streamer = false;

type Checked = "checked" | "unchecked" | "ind";

interface Payload {
    sources?: Pick<Source, "id" | "input">[];
    zones?: Pick<Zone, "id" | "source_id" | "mute" | "vol">[];
    groups?: Pick<Group, "id" | "source_id" | "mute" | "vol_delta">[];
}

interface TreeNode {
    open: boolean;
    checked: Checked;
    name: string;
    content: TreeNode[];
    payload: Payload | null;
}

interface TreeStore {
    tree: TreeNode | null;
    setTree: (newTree: TreeNode) => void;
    setChecked: (path: number[], checked: Checked) => void;
}

const setCheckedRecur = (dict: TreeNode, checked: Checked) => {
    dict.checked = checked;
    dict.content.forEach((it) => setCheckedRecur(it, checked));
};

const computeCheckedStateRecur = (dict: TreeNode): Checked => {
    if (dict.content.length === 0) {
        return dict.checked;
    }

    let c: Checked = computeCheckedStateRecur(dict.content[0]);
    for (let i = 1; i < dict.content.length; i++) {
        let curr = computeCheckedStateRecur(dict.content[i]);
        if (c === "ind" || curr === "ind" || c !== curr) {
            c = "ind";
        }
    }
    dict.checked = c;
    return c;
};

const useTreeStore = create<TreeStore>()((set) => ({
    tree: null,
    setTree: (newTree: TreeNode) => {
        set({ tree: newTree });
    },
    setChecked: (path: number[], checked: Checked) => {
        set(
            produce((s: TreeStore) => {
                // navigate to desired tree
                let curr = s.tree!;
                for (const p of path) {
                    curr = curr.content[p];
                }
                // set checked on tree and all children recursively
                setCheckedRecur(curr, checked);

                // recompute checked state
                computeCheckedStateRecur(s.tree!);
            })
        );
    },
}));

const baseDict = (open: boolean, name: string, content: TreeNode[], payload: Payload | null = null): TreeNode => {
    return {
        open: open,
        checked: "unchecked",
        name: name,
        content: content,
        payload: payload,
    };
};

const buildTreeDict = (status: Status, showInactive = false) => {
    const dictWithOptions = (source: Source) => {
    // grab zones that are playing this source
    // only take id, source_id, mute, vol as the rest is derived (i think) TODO verify
    // https://stackoverflow.com/questions/17781472/how-to-get-a-subset-of-a-javascript-objects-properties
        const zones_payload = status.zones
            .filter((zone) => zone.source_id === source.id)
            .map((zone) =>
                (({ id, source_id, mute, vol }) => ({ id, source_id, mute, vol }))(zone)
            );
        // only take id, source_id, mute, vol_delta
        const groups_payload = status.groups
            .filter((group) => group.source_id === source.id)
            .map((group) =>
                (({ id, source_id, mute, vol_delta }) => ({
                    id,
                    source_id,
                    mute,
                    vol_delta,
                }))(group)
            );
        const sources_payload = [(({ id, input }) => ({ id, input }))(source)];
        const name = `S${source.id + 1}: ${source.info!.name}`;
        return baseDict(
            false,
            name,
            [
                baseDict(false, "Stream", [], { sources: sources_payload }),
                baseDict(false, "Volume", [], {
                    zones: zones_payload,
                    groups: groups_payload,
                }),
                // baseDict(false, 'Zones', []),
            ],
            {}
        );
    };

    const statusClone: Status = JSON.parse(JSON.stringify(status));
    const sourceDicts = statusClone.sources
        .filter((source) => showInactive || getSourceInputType(source) !== "none" && getSourceInputType(source) !== "unknown")
        .map(dictWithOptions);
    const top = baseDict(false, "All", sourceDicts);
    return top;
};

interface StructuredDictAsTreeProps {
    dict: TreeNode;
    depth?: number;
    path?: number[];
}

const StructuredDictAsTree = ({ dict, depth = 0, path = [] }: StructuredDictAsTreeProps) => {
    const setChecked = useTreeStore((s) => s.setChecked);
    const checked = dict.checked;

    const handlePress = (e: React.ChangeEvent<HTMLInputElement>) => {
        setChecked(path, e.target.checked ? "checked" : "unchecked");
    };

    let entries = [];
    let i = 0;
    for (const d of dict.content) {
        let e = <StructuredDictAsTree
            key={i}
            dict={d}
            depth={depth + 1}
            path={[...path, i]}
        />
        if(!is_streamer || (is_streamer && depth === 0)) {  // depth=0 only applies to the 4 streamer outputs. This is necessary so that the tree can still save the state of the Stream checkbox without displaying it.
            entries.push(e)
        }
        i += 1;
    }

    return (
        <>
            <Box sx={{ display: "flex", flexDirection: "column", ml: 3 * depth }}>
                <FormControlLabel
                    label={dict.name}
                    control={
                        <Checkbox
                            checked={checked === "checked"}
                            indeterminate={checked === "ind"}
                            onChange={handlePress}
                        />
                    }
                />
                {entries}
            </Box>
        </>
    );
};

interface MergedPayload {
    zones: NonNullable<Payload["zones"]>;
    groups: NonNullable<Payload["groups"]>;
    sources: NonNullable<Payload["sources"]>;
}

const mergePayloads = (tree: TreeNode): MergedPayload => {
    let zones_merged: MergedPayload["zones"] = [];
    let groups_merged: MergedPayload["groups"] = [];
    let sources_merged: MergedPayload["sources"] = [];

    const p = tree.payload;
    if (p !== null && tree.checked === "checked") {
        if (p.zones !== undefined) zones_merged.push(...p.zones);
        if (p.groups !== undefined) groups_merged.push(...p.groups);
        if (p.sources !== undefined) sources_merged.push(...p.sources);
    }

    for (const subtree of tree.content) {
        const to_merge = mergePayloads(subtree);
        zones_merged.push(...to_merge.zones);
        groups_merged.push(...to_merge.groups);
        sources_merged.push(...to_merge.sources);
    }

    return {
        zones: zones_merged,
        groups: groups_merged,
        sources: sources_merged,
    };
};

interface CreatePresetModalProps {
    onClose: () => void;
    onApply?: (success: boolean, message: string) => void;
}

const CreatePresetModal = ({ onClose, onApply = () => {} }: CreatePresetModalProps) => {
    const [name, setName] = React.useState("name");
    const status = useStatusStore((s) => s.status);
    const setTree = useTreeStore((s) => s.setTree);
    const tree = useTreeStore((s) => s.tree);

    React.useEffect(() => {
        const newTree = buildTreeDict(status!);
        setTree(newTree);
    }, []);
    is_streamer = useStatusStore((s) => s.status!.info.is_streamer);

    const savePreset = () => {
    // create preset
        fetch("/api/preset", {
            method: "POST",
            headers: {
                "Content-type": "application/json",
            },
            body: JSON.stringify({
                name: name,
                state: mergePayloads(tree!),
            }),
        }).then((data) => {
            // @ts-expect-error BUG: data is a Response (no .json() call) so detail is always undefined and errors are never reported; intended fix: .then((r) => r.json()) first
            if(data.detail){
                // @ts-expect-error BUG: same as above (Response has no detail)
                if(data.detail[0].msg){
                    // @ts-expect-error BUG: same as above (Response has no detail)
                    onApply(false, data.detail[0].msg);
                    // @ts-expect-error BUG: same as above (Response has no detail)
                    throw new Error(data.detail[0].msg);
                } else {
                    // @ts-expect-error BUG: same as above (Response has no detail)
                    onApply(false, data.detail);
                    // @ts-expect-error BUG: same as above (Response has no detail)
                    throw new Error(data.detail);
                }
            }
            onApply(true, "Preset Created!")
        });
    };
    // creation of tree is delayed due to React.useEffect, so early return is required
    if (tree === null) return <div />;

    return (
        <ModalCard
            onClose={onClose}
            header="Create Preset"
            buttons={[
                ["Create Preset", () => {savePreset(); onClose();} ],
                [ "Cancel", onClose ]
            ]}
        >
            <div>Name</div>
            <TextField
                fullWidth
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
            />
            <br />
            <div>Properties</div>
            <div>
                <FormControlLabel
                    label={"Show Inactive"}
                    control={
                        <Switch
                            onClick={(e) => setTree(buildTreeDict(status!, (e.target as HTMLInputElement).checked))}
                        />
                    }
                />
            </div>
            <StructuredDictAsTree dict={tree} />
        </ModalCard>
    );
};

export default CreatePresetModal;
