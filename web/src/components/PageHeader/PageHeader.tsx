import React from "react";
import "./PageHeader.scss";
import CloseIcon from "@mui/icons-material/Close";

interface PageHeaderProps {
    title: string;
    onClose: () => void;
}

const PageHeader = ({ title, onClose }: PageHeaderProps) => {
    return (
        <div className="page-header">
            <div className="page-header-title">{title}</div>
            <div className="page-header-close" onClick={onClose}>
                <CloseIcon fontSize="inherit"></CloseIcon>
            </div>
        </div>
    );
};

export default PageHeader;
