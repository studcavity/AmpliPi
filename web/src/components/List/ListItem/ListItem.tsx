import React from "react";

import "./ListItem.scss";

interface ListItemProps {
    name: string;
    children: React.ReactNode;
    onClick?: () => void;
    nameFontSize?: string;
    footer?: React.ReactNode;
    columns?: boolean;
}

const ListItem = ({
    name,
    children,
    onClick,
    nameFontSize = "2rem",
    footer,
    columns = true
}: ListItemProps) => {
    return (
        <div
            className={columns ? "list-item-container columns" : "list-item-container"}
            onClick={onClick != undefined ? onClick : () => {}}
            style={{ cursor: onClick != undefined ? "pointer" : "default" }}
        >
            <div className="list-item-child">{children}</div>
            <div className="list-item-name" style={{ fontSize: nameFontSize }}>
                {name}
            </div>
            <div className="list-item-footer">
                {footer}
            </div>
        </div>
    );
};
export default ListItem;
