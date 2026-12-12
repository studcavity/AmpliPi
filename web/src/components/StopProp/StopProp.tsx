import React from "react";

const StopProp = ({ children }: { children: React.ReactNode }) => {
    return <div onClick={(e) => e.stopPropagation()}>{children}</div>;
};

export default StopProp;
