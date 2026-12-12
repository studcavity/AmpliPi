import React from "react";

import "./List.scss";

const List = ({ children }: { children: React.ReactNode }) => {
    return <div className="list-container">{children}</div>;
};

export default List;
